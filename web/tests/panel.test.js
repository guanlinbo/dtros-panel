"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const vm = require("node:vm");
const {webcrypto: crypto} = require("node:crypto");
const {readFileSync} = require("node:fs");
const {join} = require("node:path");

// 轻量事件驱动测试。接口使用内存样本，浏览器布局与真实登录另做联调。
function mount(fetch) {
  const events = {};
  const listen = (name,fn) => {events[name]=fn};
  const elements = {};
  const find = id => elements[id] ??= {
    addEventListener:listen,
    showModal(){this.open=true},
    close(){this.open=false},
    replaceChildren(){this.innerHTML=""},
    querySelector(){return {value:"domain"}}
  };
  const document = {
    getElementById:find,
    addEventListener:listen,
    body:{classList:{add(){},remove(){}}}
  };
  const app = vm.createContext({
    URL,crypto,TextEncoder,AbortSignal,document,fetch,location:{protocol:"https:"},
    window:{isSecureContext:true,addEventListener:listen},
    FormData:class {constructor(obj){return Object.entries(obj)}},
    setTimeout(){},clearTimeout(){}
  });
  for(const file of ["rules.js","panel.js"]) {
    vm.runInContext(readFileSync(join(__dirname,"..",file),"utf8"),app);
  }
  return {
    html:id=>find(id).innerHTML,
    previousClose:()=>events.close(),
    async click(act,key=""){
      events.click({target:{closest:()=>({dataset:{act,key}})}});
      await new Promise(resolve=>setImmediate(resolve));
    },
    async submit(fields={}){
      events.submit({preventDefault(){},target:fields});
      await new Promise(resolve=>setImmediate(resolve));
      assert.equal(find("message").textContent,"");
    }
  };
}

test("演示策略的新增、保存与发布均不发起请求",async()=>{
  let count=0;
  const ui=mount(()=>{count++;throw Error("unexpected API request")});
  assert.match(ui.html("bar"),/演示模式/);
  await ui.click("add");
  ui.previousClose();
  assert.match(ui.html("dialog"),/添加规则/);
  await ui.submit({kind:"domain",value:"site.example.net",priority:"1",action:"deny"});
  assert.match(ui.html("rows"),/site\.example\.net/);
  await ui.click("save");
  await ui.submit();
  assert.match(ui.html("main"),/草稿 v13/);
  await ui.click("publish");
  await ui.submit();
  assert.match(ui.html("main"),/v13 · 当前生效/);
  assert.equal(count,0);
});

test("同源登录、轮换、读取、提交草稿和退出，切换环境后清空状态",async()=>{
  const requests=[];
  const api=async(path,opts)=>{
    requests.push({path,opts});
    const version={id:"v1",revision:1,rules:[],published_at:"2026-12-20",default_action:"allow"};
    const result={
      "/auth/login":{access_token:"expired",expires_at:0,refresh_token:"once"},
      "/auth/refresh":{access_token:"current",expires_at:Date.now()/1000+600},
      "/routing/policies":[{id:"policy",name:"<b>目标</b>",scope:"global",active_revision:1}],
      "/routing/policies/policy/versions":opts.method==="POST"?{revision:2,version_id:"v2"}:[version],
      "/routing/versions/v1/receipts":[],
      "/auth/logout":null
    };
    const data=result[path.replace(/^\/api\/v1\/admin/,"")];
    if(data===undefined)throw Error("unexpected path");
    return {ok:true,json:async()=>({code:"ok",data})};
  };
  const ui=mount(api);
  await ui.click("account");
  await ui.submit({});
  assert.match(ui.html("bar"),/真实环境/);
  assert.match(ui.html("main"),/&lt;b&gt;目标&lt;\/b&gt;/);
  assert.equal(requests[1].opts.body,JSON.stringify({refresh_token:"once"}));
  assert.equal(requests[2].opts.headers.Authorization,"Bearer current");
  await ui.click("add");
  await ui.submit({kind:"network",value:"192.0.2.1/24",priority:"0",action:"allow"});
  await ui.click("save");
  await ui.submit({otp:"sample"});
  const draft=requests.find(r=>r.path.endsWith("/versions")&&r.opts.method==="POST");
  assert.deepEqual(JSON.parse(draft.opts.body),{default_action:"allow",otp:"sample",rules:[{kind:"network",value:"192.0.2.0/24",priority:0,action:"allow"}]});
  await ui.click("account");
  await ui.submit();
  assert.equal(requests.at(-1).path,"/api/v1/admin/auth/logout");
  assert.match(ui.html("bar"),/演示模式/);
  assert.doesNotMatch(ui.html("main"),/&lt;b&gt;目标/);
});
