import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {test} from "node:test";
import vm from "node:vm";
import {deflateRawSync} from "node:zlib";

const source = name => readFileSync(new URL("../internal/library/" + name, import.meta.url), "utf8");
function output() {
  return {replaceChildren(...parts) {
    this.parts = parts;
    this.textContent = parts.map(part => part.textContent ?? part).join("");
  }};
}
const context = vm.createContext({File, TextDecoder, TextEncoder, Response, TransformStream,
  DecompressionStream, localize: en => en, nameNode: textContent => ({textContent, translate:false})});
const gallerySource = source("gallery.js");
vm.runInContext(gallerySource.slice(gallerySource.indexOf("function formatBytes"), gallerySource.indexOf("// Keep user-provided")), context);
const readZip = vm.runInContext(source("zip.js") + "\nzipMedia", context);

// Small ZIP32 fixtures, including the data descriptors written by Go's ZIP exporter.
function zip(...entries) {
  const data = [], index = [];
  let offset = 0;
  for (const {name, method = 0, flags = 0, size = 9, crc = 0xcbf43926} of entries) {
    const path = Buffer.from(name);
    const original = Buffer.from("123456789");
    const bytes = method ? deflateRawSync(original) : original;
    const local = Buffer.alloc(30), central = Buffer.alloc(46);
    local.writeUInt32LE(0x04034b50);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(flags, 6);
    local.writeUInt16LE(method, 8);
    local.writeUInt16LE(path.length, 26);
    central.writeUInt32LE(0x02014b50);
    local.copy(central, 6, 4);
    central.writeUInt32LE(offset, 42);
    const descriptor = Buffer.alloc(16);
    descriptor.writeUInt32LE(0x08074b50);
    descriptor.writeUInt32LE(crc, 4);
    descriptor.writeUInt32LE(bytes.length, 8);
    descriptor.writeUInt32LE(size, 12);
    descriptor.copy(central, 16, 4);
    if (!(flags & 8)) descriptor.copy(local, 14, 4);
    data.push(local, path, bytes);
    index.push(central, path);
    offset += local.length + path.length + bytes.length;
    if (flags & 8) {
      data.push(descriptor);
      offset += descriptor.length;
    }
  }
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50);
  end.writeUInt16LE(entries.length, 8);
  end.writeUInt16LE(entries.length, 10);
  end.writeUInt32LE(Buffer.concat(index).length, 12);
  end.writeUInt32LE(offset, 16);
  return new File([...data, ...index, end], "family.zip");
}

test("nested media, duplicate basenames, Japanese names and macOS metadata", async () => {
  const archive = zip({name:"a/夏.JPG", flags:8}, {name:"b/夏.JPG", method:8},
    {name:Buffer.from("93fa967b2e6d6f76", "hex")}, {name:"__MACOSX/a.JPG"},
    {name:"._x.heic"}, {name:"folder/"}, {name:"nested.zip"}, {name:"../x.jpg"}, {name:"x.json"});
  const {files, skipped} = await readZip(archive, 9);
  assert.equal(skipped.length, 3);
  assert.deepEqual(Array.from(files, f => f.name), ["夏.JPG","夏.JPG","日本.mov"]);
  assert.equal(files[2].type, "video/quicktime");
  for (const entry of files) assert.equal(await (await entry.extract()).text(), "123456789");
});

test("reject broken archives and guard declared and actual sizes", async () => {
  await assert.rejects(readZip(new File(["bad"], "bad.zip"), 10));
  await assert.rejects(readZip(zip({name:"x.jpg", flags:1}), 10), /Encrypted/);
  await assert.rejects(readZip({size: 2 * 1024 ** 3 + 1}, 10), /2\.1 GB/);
  await assert.rejects(readZip(zip({name:"a.jpg", size:3e9}, {name:"b.jpg", size:3e9}), 10), /5\.4 GB/);
  await assert.rejects(readZip(zip(...Array(2001).fill({name:"a.jpg"})), 10), /2,000/);
  const {files, skipped} = await readZip(zip({name:"large.mov",size:11},
    {name:"bad.jpg",crc:1},{name:"wrong.jpg",method:8,size:4}), 10);
  assert.equal(skipped.length, 1);
  await assert.rejects(files[0].extract(), /Invalid ZIP data/);
  await assert.rejects(files[1].extract(), /Expanded size/);
});

test("mixed selection retries only the failed transfer and never sends the ZIP", async () => {
  const nodes = {input:{files:[zip({name:"a.jpg"}, {name:"b.mp4",method:8}),
    new File(["x"],"c.png",{type:"image/png"})]}, button:{textContent:"Upload"}, progress:{},
    output:output(), a:{}, "[data-skipped]":{querySelector:()=>({replaceChildren(){}})}};
  const form = {dataset:{limitMib:"100", album:"/?album=test"},querySelector:selector=>nodes[selector]};
  const sent = [], states = {};
  let redirects = 0;
  Object.assign(context, {URLSearchParams, FormData, document:{querySelector:()=>form},
    prepareReceipt:action=>{assert.equal(action,"upload");return "test";},
    location:{replace:url=>{assert.equal(url,"/?album=test&receipt=test");redirects++;}}, setTimeout:fn=>fn(), fetch:async (url,init)=>{
      if (!init) return {ok:true,json:async()=>states};
      if (url === "s3") {
        const file = init.body.get("file");
        sent.push(file.name);
        assert.notEqual(file.name,"family.zip");
        states[file.name]="ready";
        return {ok:sent.length !== 2};
      }
      return {ok:true,json:async()=>({url:"s3",fields:{},id:init.body.get("name")})};
    }});
  vm.runInContext(source("upload.js"),context);
  await nodes.input.onchange();
  assert.match(nodes.output.textContent,/Photos: 2 · Videos: 1/);
  const event = {preventDefault(){}};
  await form.onsubmit(event);
  assert.match(nodes.button.textContent,/Retry failed/);
  await form.onsubmit(event);
  assert.deepEqual(sent,["a.jpg","b.mp4","c.png","b.mp4"]);
  assert.equal(redirects,1);
});

for (const ready of [0,1]) test("ZIP duplicates return to the album with counts, imported=" + ready, async () => {
  let count, dest;
  const nodes = {input:{files:[zip({name:"a.jpg"}, {name:"b.jpg"})]}, button:{textContent:"Upload"},
    progress:{}, output:output(), a:{}, "[data-skipped]":{querySelector:()=>({replaceChildren(){}})}};
  const form = {dataset:{limitMib:"1", album:"/?album=test"},querySelector:selector=>nodes[selector]};
  Object.assign(context, {URLSearchParams, FormData, document:{querySelector:()=>form},
    prepareReceipt:(action,counts)=>{assert.equal(action,"upload");count=counts;return "result";},
    location:{replace:url=>dest=url}, setTimeout:fn=>fn(),
    fetch:async (url,init)=>{
      if (!init) return {ok:true,json:async()=>({"a.jpg":ready?"ready":"duplicate","b.jpg":"duplicate"})};
      if (url==="s3") return {ok:true};
      return {ok:true,json:async()=>({url:"s3",fields:{},id:init.body.get("name")})};
    }});
  vm.runInContext(source("upload.js"),context);
  await nodes.input.onchange();
  await form.onsubmit({preventDefault(){}});
  assert.equal(count.imported,ready);
  assert.equal(count.duplicates,2-ready);
  assert.equal(count.resetGallery,true);
  assert.equal(dest,"/?album=test&receipt=result");
});

test("partial imports report corrupt and skipped entries without uploading them", async () => {
  const nodes = {input:{files:[zip({name:"bad.jpg",crc:0}, {name:"huge.mp4",size:2**21},
    {name:"good.jpg"})]}, button:{textContent:"Upload"}, progress:{}, output:output(), a:{},
    "[data-skipped]":{querySelector:()=>({replaceChildren(){}})}};
  const form = {dataset:{limitMib:"1", album:"/?album=test"},querySelector:selector=>nodes[selector]};
  const sent = [];
  Object.assign(context, {URLSearchParams, FormData, document:{createElement:()=>({append(){}}),querySelector:()=>form},
    location:{replace:()=>assert.fail("result should stay visible")}, setTimeout:fn=>fn(),
    fetch:async (url,init)=>{
      if (!init) return {ok:true,json:async()=>({original:"ready"})};
      if (url==="s3") {
        sent.push(init.body.get("file").name);
        return {ok:true};
      }
      return {ok:true,json:async()=>({url:"s3",fields:{},id:"original"})};
    }});
  vm.runInContext(source("upload.js"),context);
  await nodes.input.onchange();
  assert.equal(nodes["[data-skipped]"].hidden,false);
  await form.onsubmit({preventDefault(){}});
  assert.deepEqual(sent,["good.jpg"]);
  assert.match(nodes.output.textContent,/1 imported/);
  assert.match(nodes.output.textContent,/bad.jpg/);
  assert.ok(nodes.output.parts.some(part => part.translate === false && part.textContent.includes("bad.jpg")));
  assert.equal(nodes.a.hidden,false);
});

test("upload receipts use localized counts and a distinct all-duplicate message", () => {
  const gallery = source("gallery.js");
  const render = vm.runInContext(gallery.slice(gallery.indexOf("function importMessage"), gallery.indexOf("function prepareReceipt")) + "\nimportMessage", context);
  assert.equal(render({imported:12,duplicates:3}), "12 imported. 3 duplicates skipped.");
  assert.equal(render({imported:0,duplicates:2}), "All files are already in this space.");
  const japanese = vm.runInNewContext(gallery.slice(gallery.indexOf("function importMessage"), gallery.indexOf("function prepareReceipt")) + "\nimportMessage", {localize:(_,ja)=>ja});
  assert.equal(japanese({imported:12,duplicates:3}), "12件を取り込みました。重複3件をスキップしました。");
  assert.equal(japanese({imported:0,duplicates:1}), "すべてのファイルがこのスペースに登録済みです。");
});
