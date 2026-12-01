"use strict";

const assert = require("assert");
const { CertificatePolicy, installCertificatePolicy } = require("./certificate_policy.cjs");

const policy = new CertificatePolicy(false);
const handlers = [];
const session = { setCertificateVerifyProc: (handler) => handlers.push(handler) };
installCertificatePolicy(session, policy);
const verify = (mark) => new Promise((resolve) => policy.verify({
  hostname: "self.example",
  certificate: { fingerprint256: mark },
}, resolve));

(async () => {
  assert.strictEqual(await verify("AA"), -3);
  policy.trust("https://self.example/path");
  installCertificatePolicy(session, policy);
  assert.strictEqual(handlers.length, 4);
  assert.strictEqual(await new Promise((resolve) => handlers.at(-1)({ hostname: "self.example", certificate: { fingerprint256: "AA" } }, resolve)), 0);
  assert.strictEqual(await verify("BB"), -3);
  process.stdout.write("certificate continue policy: ok\n");
})().catch((error) => {
  process.stderr.write(`${error.stack || error}\n`);
  process.exitCode = 1;
});
