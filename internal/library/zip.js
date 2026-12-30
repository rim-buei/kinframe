// Read the ZIP32 directory first. Entries retain only a reference to the
// archive and offsets, so preview polling and retries never pin expanded files.
const zipMedia = (() => {
  const types = new Map(Object.entries({
    jpg: "image/jpeg", jpeg: "image/jpeg", png: "image/png", gif: "image/gif",
    webp: "image/webp", heic: "image/heic", heif: "image/heif",
    mp4: "video/mp4", mov: "video/quicktime", m4v: "video/x-m4v",
    webm: "video/webm", mkv: "video/x-matroska", avi: "video/x-msvideo", ogv: "video/ogg"
  }));
  let canInflate = false;
  try {
    new DecompressionStream("deflate-raw");
    canInflate = true;
  } catch {
    // Stored entries still work without native DEFLATE support.
  }
  const crcTable = Uint32Array.from({length: 256}, (_, value) => {
    for (let i = 0; i < 8; i++) value = (value >>> 1) ^ ((value & 1) ? 0xedb88320 : 0);
    return value;
  });

  async function view(blob, start, length) {
    return new DataView(await blob.slice(start, start + length).arrayBuffer());
  }

  function filename(bytes, flags) {
    try {
      return new TextDecoder("utf-8", {fatal: true}).decode(bytes);
    } catch {
      if (flags & 0x800) throw Error("Invalid UTF-8");
      return new TextDecoder("shift_jis", {fatal: true}).decode(bytes);
    }
  }

  async function extract(archive, entry, end) {
    const {offset, packed, size, method, crc, name, type} = entry;
    const header = await view(archive, offset, 30);
    if (header.getUint32(0, true) !== 0x04034b50 || header.getUint16(6, true) & 1 ||
        header.getUint16(8, true) !== method) throw Error("Invalid local header");
    // Sizes come from the directory, including when a data descriptor follows.
    const start = offset + 30 + header.getUint16(26, true) + header.getUint16(28, true);
    if (start + packed > end || (!method && packed !== size)) throw Error("Invalid range");
    const body = archive.slice(start, start + packed);
    let stream = body.stream();
    if (method) stream = stream.pipeThrough(new DecompressionStream("deflate-raw"));
    let actual = 0, checksum = -1;
    const checked = stream.pipeThrough(new TransformStream({
      transform(chunk, controller) {
        actual += chunk.length;
        if (actual > size) throw Error("Expanded size exceeds declaration");
        for (let i = 0; i < chunk.length; i++) {
          checksum = crcTable[(checksum ^ chunk[i]) & 255] ^ (checksum >>> 8);
        }
        if (method) controller.enqueue(chunk);
      }
    }));
    const expanded = await new Response(checked).blob();
    if (actual !== size || (~checksum >>> 0) !== crc) throw Error("Invalid ZIP data");
    return new File([method ? expanded : body], name, {type});
  }

  return async function readArchive(archive, limit) {
    const invalid = localize("Invalid or unsupported ZIP.", "破損しているか、対応していないZIPです。");
    if (archive.size > 2 * 1024 ** 3) throw Error(localize("ZIP exceeds the limit (about 2.1 GB).", "ZIP が上限（約2.1 GB）を超えています。"));
    const tail = await view(archive, Math.max(0, archive.size - 65557), 65557);
    // The end record is 22 bytes plus a comment of up to 65535 bytes.
    let p = tail.byteLength - 22;
    while (p >= 0 && (tail.getUint32(p, true) !== 0x06054b50 ||
           p + 22 + tail.getUint16(p + 20, true) !== tail.byteLength)) p--;
    if (p < 0 || tail.getUint32(p + 4, true) !== 0) throw Error(invalid);
    const count = tail.getUint16(p + 10, true);
    const length = tail.getUint32(p + 12, true);
    const start = tail.getUint32(p + 16, true);
    if (count !== tail.getUint16(p + 8, true) || start + length !== archive.size - tail.byteLength + p ||
        length > 8 * 1024 ** 2) throw Error(invalid);
    if (count > 2000) throw Error(localize("More than 2,000 ZIP entries.", "ZIP 内の項目が2,000件を超えています。"));
    const dir = await view(archive, start, length);
    const files = [], skipped = [];
    const offsets = new Set();
    let total = 0, pos = 0;
    for (let i = 0; i < count; i++) {
      if (pos + 46 > length || dir.getUint32(pos, true) !== 0x02014b50) throw Error(invalid);
      const u16 = n => dir.getUint16(pos + n, true);
      const u32 = n => dir.getUint32(pos + n, true);
      const flags = u16(8), method = u16(10), crc = u32(16), packed = u32(20), size = u32(24);
      const nameLength = u16(28), offset = u32(42), mode = u32(38) >>> 28;
      const next = pos + 46 + nameLength + u16(30) + u16(32);
      if (next > length || u16(34) || offset + 30 + packed > start || size === 0xffffffff) throw Error(invalid);
      if (offsets.has(offset)) throw Error(invalid);
      offsets.add(offset);
      if (flags & 1) throw Error(localize("Encrypted ZIPs aren't supported.", "暗号化されたZIPには対応していません。"));
      total += size;
      if (total > 5 * 1024 ** 3) throw Error(localize("Expanded ZIP exceeds the limit (about 5.4 GB).", "展開後の容量が上限（約5.4 GB）を超えています。"));
      const bytes = new Uint8Array(dir.buffer, pos + 46, nameLength);
      pos = next;
      let path;
      try {
        path = filename(bytes, flags).replaceAll("\\", "/");
      } catch {
        skipped.push({path: "#" + (i + 1), reason: localize("Invalid filename", "ファイル名を読み取れません")});
        continue;
      }
      const parts = path.split("/");
      const name = parts.at(-1);
      if (!name || parts.includes("__MACOSX") || name.startsWith("._") || /^(\.DS_Store|Thumbs\.db)$/i.test(name)) continue;
      const type = types.get(/\.([a-z0-9]+)$/i.exec(name)?.[1].toLowerCase());
      let reason;
      if (!type || (method !== 0 && method !== 8) || mode === 10 || mode === 4 ||
          parts.includes("..") || path.startsWith("/") || /[\x00-\x1f]/.test(path) ||
          new TextEncoder().encode(name).length > 240 || !size) {
        reason = localize("Unsupported file", "対象外");
      } else if (size > limit) {
        reason = localize("Over size limit", "サイズ超過");
      } else if (method && !canInflate) {
        reason = localize("Browser cannot decompress this file", "このブラウザでは展開できません");
      }
      if (reason) {
        skipped.push({path, reason});
        continue;
      }
      const entry = {name, type, size, path, offset, packed, method, crc};
      entry.extract = () => extract(archive, entry, start);
      files.push(entry);
    }
    if (pos !== length) throw Error(invalid);
    return {files, skipped};
  };
})();
