"use strict";

const fingerprint = (certificate) => String(certificate?.fingerprint256 || certificate?.fingerprint || certificate?.data || "").trim();

class CertificatePolicy {
  constructor(allowAll = false) {
    this.allowAll = allowAll;
    this.pending = new Map();
    this.trusted = new Set();
  }

  verify(request, callback) {
    const identity = this.observe(request);
    callback(this.allowAll || (identity && this.trusted.has(identity)) ? 0 : -3);
  }

  observe(request) {
    const host = String(request?.hostname || "").toLowerCase();
    const mark = fingerprint(request?.certificate);
    const identity = host && mark ? `${host}\0${mark}` : "";
    if (identity) this.pending.set(host, identity);
    return identity;
  }

  trust(rawURL) {
    const url = new URL(rawURL);
    if (url.protocol !== "https:") throw new Error("Only an HTTPS certificate can be trusted");
    const identity = this.pending.get(url.hostname.toLowerCase());
    if (!identity) throw new Error("The failed certificate is no longer available; reload the page and try again");
    this.trusted.add(identity);
  }

}

const installCertificatePolicy = (session, policy) => {
  session.setCertificateVerifyProc(null);
  session.setCertificateVerifyProc((request, callback) => policy.verify(request, callback));
};

module.exports = { CertificatePolicy, installCertificatePolicy };
