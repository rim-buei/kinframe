const form = document.querySelector("#upload");
if (form) form.onsubmit = async event => {
  event.preventDefault();
  const files = [...form.querySelector("input").files];
  const status = form.querySelector("output");
  form.querySelector("button").disabled = true;
  try {
    for (const [i, file] of files.entries()) {
      status.textContent = "Uploading " + (i + 1) + " of " + files.length;
      const request = body => fetch(location.href, {method:"POST", body:new URLSearchParams(body)});
      const response = await request({action:"upload", name:file.name, size:file.size, mime:file.type});
      if (!response.ok) throw Error("Cannot start upload");
      const {url, fields, id} = await response.json();
      const data = new FormData();
      for (const [key,value] of Object.entries(fields)) data.append(key,value);
      data.append("file",file);
      if (!(await fetch(url,{method:"POST",body:data})).ok) throw Error("Upload failed");
      if (!(await request({action:"complete",item:id})).ok) throw Error("Check the album before retrying");
    }
    location.replace(location.href.split("&after=")[0]);
  } catch (e) {
    status.textContent = e.message;
    form.querySelector("button").disabled = false;
  }
};
