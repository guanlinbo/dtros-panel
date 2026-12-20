"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const {readFileSync} = require("node:fs");
const {join} = require("node:path");
const vm = require("node:vm");

const read = file => readFileSync(join(__dirname, "..", file), "utf8");
const {canonical, probe, regions} = vm.runInNewContext(read("rules.js") + "\nRules", {URL});

test("域名、后缀、IDNA 与 URL，只接受主机名", () => {
  assert.equal(canonical("domain","https://Bücher.example/path?a"),"xn--bcher-kva.example");
  assert.equal(canonical("suffix","Sub.EXAMPLE.org."),"sub.example.org");
  for (const text of ["127.0.0.1","*.example.com","http://a@b.org","https://a.org:443","a..b","a_b","-a.test"]) {
    assert.throws(() => canonical("domain", text), text);
  }
});

test("IPv4、IPv6 地址和网段按掩码规范化", () => {
  for (const [input, expected] of Object.entries({
    "192.0.2.23": "192.0.2.23/32",
    "192.0.2.255/25": "192.0.2.128/25",
    "192.0.2.255/0": "0.0.0.0/0",
    "2001:DB8:0:0::": "2001:db8::/128",
    "2001:db8:1234:5678::1234/49": "2001:db8:1234::/49",
    "::": "::/128"
  })) assert.equal(canonical("network",input), expected);
  for (const value of ["1.2.3.04","1.2.3.256","1.2.3.4/33","::/129","::ffff:c000:0201","0::1::2","fe80::1%eth0"]) {
    assert.throws(() => canonical("network", value), value);
  }
});

test("国家代码与服务端一致，未知归属保守拒绝", () => {
  assert.equal(regions.length,249);
  const authority=read("../internal/routing/country.go").split("var countries")[0].match(/\b[A-Z]{2}\b/g);
  assert.deepEqual(Array.from(regions),authority);
  assert.equal(canonical("country","jp"),"JP");
  for(const c of ["EU", "XX","UK","ZZ"]) assert.throws(() => canonical("country",c));
  const version={default_action:"allow",rules:[{kind:"country",target:"JP",action:"deny"}]};
  assert.ok(probe(version,"","192.0.2.1","").unknown);
  assert.equal(probe(version,"","192.0.2.1","JP").action,"deny");
  assert.equal(probe(version,"","192.0.2.1","SG").action,"allow");
});

test("域名命中后仍然匹配实际连接 IP，分别保留第一条匹配", () => {
  const version={default_action:"allow",rules:[
    {kind:"domain",target:"safe.example.org",action:"allow"},
    {kind:"suffix",target:"example.org",action:"deny"},
    {kind:"network",target:"192.0.2.0/24",action:"deny"},
    {kind:"network",target:"192.0.2.42/32",action:"allow"},
    {kind:"network",target:"2001:db8::/32",action:"deny"}
  ]};
  const safe = "safe.example.org";
  assert.equal(probe(version,safe,"192.0.2.42","").action,"deny");
  assert.equal(probe(version,safe,"2001:db8::1","").action,"deny");
  assert.equal(probe(version,safe,"198.51.100.1","").action,"allow");
  assert.equal(probe(version,"sub.example.org","198.51.100.1","").action,"deny");
  assert.equal(probe(version,"notexample.org","198.51.100.1","").action,"allow");
});

test("静态入口不依赖远程资源，不嵌入脚本和事件处理器", () => {
  const text=read("index.html");
  assert.doesNotMatch(text,/\son\w+=|<script(?![^>]*\bsrc=)|(?:src|href)="(?!\.\/)/i);
  assert.doesNotMatch(read("panel.js"),/\b(?:localStorage|sessionStorage|document\.cookie|indexedDB)\b/);
});
