"use strict";

const assert = require("node:assert/strict");
const http = require("node:http");
const { resetBrowserViewport } = require("./browser_hub.cjs");

const requests = [];
const server = http.createServer(async (request, response) => {
  let body = "";
  for await (const chunk of request) body += chunk;
  requests.push({ method: request.method, url: request.url, cookie: request.headers.cookie, body });
  response.setHeader("content-type", "application/json");
  if (request.url === "/runtimes") response.end(JSON.stringify({ runtimes: [{ id: "r1" }, { id: "r2" }] }));
  else if (request.url === "/rt/r1/browser/tabs") response.end(JSON.stringify({ tabs: [] }));
  else if (request.url === "/rt/r2/browser/tabs") response.end(JSON.stringify({ tabs: [{ id: "t7", target: "page-target" }] }));
  else if (request.url === "/rt/r2/browser/input") response.end(JSON.stringify({ result: "ok" }));
  else { response.statusCode = 404; response.end(JSON.stringify({ error: "not found" })); }
});

server.listen(0, "127.0.0.1", async () => {
  try {
    const { port } = server.address();
    await resetBrowserViewport(`http://127.0.0.1:${port}/?token=ignored`, "secret", "page-target");
    assert.equal(requests.length, 4);
    assert.ok(requests.every((request) => request.cookie === "reasonix_token=secret"));
    assert.deepEqual(JSON.parse(requests[3].body), { tab: "t7", action: "reset_viewport" });
    console.log("independent browser reset viewport: ok");
  } finally {
    server.close();
  }
});
