"use strict";
(() => {
const $ = id=>document.getElementById(id);
const esc = s => String(s??"").replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]));
const paths={
 route:"M4 7a3 3 0 1 0 6 0a3 3 0 1 0-6 0 M14 17a3 3 0 1 0 6 0a3 3 0 1 0-6 0 M10 7h7a2.5 2.5 0 0 1 0 5H7a2.5 2.5 0 0 0 0 5h7",
 list:"M4 5h16v14H4z M4 10h16M9 10v9",
 layers:"M2 7l10-5 10 5-10 5z M2 12l10 5 10-5 M2 17l10 5 10-5",
 time:"M3 11a9 9 0 1 1 2 7 M3 5v6h6 M12 7v5l3 2",
 check:"M5 12l4 4L19 6",sites:"M4 3h16v7H4z M4 14h16v7H4z M8 6.5h1 M8 17.5h1",
 test:"M12 2v4M12 18v4M2 12h4M18 12h4 M4 12a8 8 0 1 0 16 0a8 8 0 1 0-16 0 M11 12a1 1 0 1 0 2 0a1 1 0 1 0-2 0",
 help:"M3 5q5-3 9 0 4-3 9 0v15q-4-3-9 0-5-3-9 0z M12 5v15",
 x:"M6 6l12 12M6 18L18 6",plus:"M5 12h14M12 5v14",menu:"M3 6h18M3 12h18M3 18h18",
 down:"M6 9l6 6 6-6",left:"M15 6l-6 6 6 6",right:"M9 6l6 6-6 6",
 refresh:"M20 10a8 8 0 0 0-14-4L3 9 M3 4v5h5M4 14a8 8 0 0 0 14 4l3-3M21 20v-5h-5",
 search:"M3 10a7 7 0 1 0 14 0a7 7 0 1 0-14 0 M15 15l6 6",
 domain:"M2 12a10 10 0 1 0 20 0a10 10 0 1 0-20 0 M2 12h20M12 2Q4 12 12 22Q20 12 12 2",
 country:"M5 21V4q4-2 8 0t7 0v10q-3 2-7 0t-8 0",
 network:"M9 2h6v6H9zM2 16h6v6H2zM16 16h6v6h-6zM12 8v4M5 16v-4h14v4",
 suffix:"M12 4v16M5 8l14 8M5 16l14-8",
 edit:"M4 16L17 3l4 4-13 13-5 1z M14 6l4 4",
 trash:"M4 6h16M6 6l1 15h10l1-15 M9 6V3h6v3 M10 10v7M14 10v7",
 login:"M14 4h6v16h-6M3 12h12M10 7l5 5-5 5",
 shield:"M12 2l8 3v7q-1 6-8 10-7-4-8-10V5zM8 11l3 3 5-5",
 deny:"M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0 M6 6l12 12",
 arrow:"M5 12h14M14 7l5 5-5 5"
};
const icon=name=>`<svg viewBox="0 0 24 24" aria-hidden="true"><path d="${paths[name]}"/></svg>`;
const button=(act,label,ic,cls="",arg="",disabled=false)=>`<button type="button" class="${cls}" data-act="${act}" data-key="${esc(arg)}" ${disabled?"disabled":""}>${ic?icon(ic):""}${esc(label)}</button>`;
const tool=(act,label,ic,arg="")=>`<button type="button" class="tool" aria-label="${label}" title="${label}" data-act="${act}" data-key="${esc(arg)}">${icon(ic)}</button>`;
const options=(map,chosen)=>Object.entries(map).map(([k,v])=>`<option value="${esc(k)}" ${k===chosen?"selected":""}>${esc(v)}</option>`).join("");
const scopes={global:"全局",group:"节点组",node:"单个节点",plan:"套餐版本",subscription:"单个订阅"};
const kinds={domain:"精确域名",suffix:"域名后缀",network:"IP / CIDR",country:"国家 / 地区"};
const actions={deny:"拒绝",allow:"允许"};
const tabs={rules:"路由管理",policies:"策略列表",versions:"版本历史",receipts:"节点回执"};
const labels={applied:"已应用",failed:"失败",removed:"已移除"};
const stamp=t=>t?new Date(t).toLocaleString("sv-SE").slice(0,16):"—";
const now=()=>new Date().toISOString();
const initial=()=>({revision:0,default_action:"allow",rules:[],receipts:[]});
const demoRules=[
 ["domain","ads.example.com","deny"],["suffix","tracker.example.org","deny"],["network","192.0.2.0/24","deny"],
 ["country","JP","deny"],["domain","api.example.com","allow"],["network","2001:db8::/32","deny"],
 ["country","SG","allow"],["suffix","media.example.net","allow"],["suffix","analytics.example.com","deny"],
 ["domain","mirror.example.net","allow"],["network","198.51.100.0/24","deny"],["country","US","allow"]
].map(([kind,target,action],i)=>({kind,target,action,priority:(i+1)*10}));
function sample(name,scope,index,count) {
 const active=12-index*3;
 const versions=[active,active-1,active-2].map((revision,i)=>{
  const created_at=new Date(Date.now()-(2+i*48)*3600000).toISOString();
  const receipts=["HK-01","JP-02","SG-01","US-03","DE-01","KR-01"].slice(0,6-index).map((node_id,j)=>({node_id,created_at,state:j===5?"failed":"applied",error_code:j===5?"CONFIG_REJECTED":""}));
  return {revision,id:scope+revision,created_at,published_at:created_at,default_action:"allow",rules:demoRules.slice(index,count-i),receipts};
 });
 return {id:scope,name,scope,active_revision:active,versions,target:index?["","亚洲节点组","标准月付 v2"][index]:"所有节点"};
}
function demo(){return [sample("全局访问策略","global",0,12),sample("亚太节点策略","group",1,9),sample("标准套餐策略","plan",2,7)]}
let policies=demo(),policy=policies[0],version=policy.versions[0],work=null;
let session=null,tab="rules",page=1,search="",kind="",action="",busy=false,toastTimer;
const view=()=>work||version;
const actionTag=a=>`<span class="tag ${a}">${icon(a==="allow"?"check":"deny")}${actions[a]}</span>`;
const targetOf=p=>p.target||p.group_id||p.node_id||p.version_id||p.subscription_id||"所有节点";
const status=v=>!v?.revision?"未发布":v.revision===policy.active_revision?"当前生效":v.published_at?"历史版本":"草稿";
function toast(msg){$("toast").textContent=msg;$("toast").className="show";clearTimeout(toastTimer);toastTimer=setTimeout(()=>$("toast").className="",3600)}
function clearSearch(){page=1;search=kind=action=""}
function render(){
 $("closeMenu").innerHTML=icon("x");
 $("nav").innerHTML=`<small>策略管理</small>${Object.entries(tabs).map(([id,text],i)=>button("tab",text,["route","layers","time","sites"][i],tab===id?"active":"",id,id!=="policies"&&!policy)).join("")}
 <small>工具</small>${button("probe","规则试算","test","","",!policy)}${button("help","使用指南","help")}`;
 $("account").innerHTML=`<div class="avatar">${session?"A":"D"}</div><div><strong>${session?"管理员":"演示工作区"}</strong><small>${session?"已连接 API":"本地示例数据"}</small></div>${tool("account",session?"退出登录":"连接管理端","login")}`;
 $("bar").innerHTML=`<div class="crumb">${tool("menu","打开侧栏","menu")}${icon("shield")}访问控制${icon("right")}<b>${tabs[tab]}</b></div>
 <div class="buttons"><span class="mode ${session?"live":""}">${session?"真实环境":"演示模式"}</span>${tool("refresh","刷新数据","refresh")}${button("account",session?"退出登录":"登录管理端","","border")}</div>`;
 $("main").innerHTML=`<div class="heading"><h1>${tabs[tab]}</h1><div class="buttons">${button("probe","规则试算","test","border","",!policy)}${button("new","新建策略","plus","primary")}</div></div>${!policy||tab==="policies"?policyList():banner()+({rules:rulePanel,versions:versionList,receipts:receiptList}[tab])()}`;
 if(policy&&tab==="rules")renderRows();
}
function banner(){
 const v=view(),deny=v.rules.filter(r=>r.action==="deny").length;
 const stat=(name,value)=>`<div><span>${name}</span><strong>${value}</strong></div>`;
 return `<section class="banner">
 <div class="title"><button data-act="switch">${esc(policy.name)}${icon("down")}</button><span>${version.revision?"v"+version.revision+" · ":""}${work?"编辑中":status(version)}</span></div>
 <div class="meta">${icon("domain")}${scopes[policy.scope]}范围 <i></i> 默认${actions[v.default_action]} <i></i>${button("settings","修改默认动作","edit")}</div>
 <div class="stats">${stat("全部规则",v.rules.length)}${stat("拒绝",deny)}${stat("允许",v.rules.length-deny)}
 <button data-act="tab" data-key="receipts"><span>版本回执 ${icon("right")}</span><strong>${version.receipts.length}</strong></button></div>
 </section>${work?`<div class="notice"><b>本地有未保存的修改</b><div class="buttons">${button("discard","放弃修改")}${button("save","保存草稿","","primary")}</div></div>`:
 (!version.published_at&&version.revision>Number(policy.active_revision)?`<div class="notice"><b>草稿 v${version.revision} 尚未发布</b>${button("publish","发布版本","","primary")}</div>`:"")}`;
}
function panel(title,content,controls=""){
 return `<section class="panel"><div class="panelHead"><h2>${title}</h2>${controls}</div>${content}</section>`;
}
function rulePanel(){
 const controls=`<div class="buttons">${button("add","添加规则","plus","primary")}</div>`;
 return panel("访问规则",`<div class="filters"><div class="query">${icon("search")}<input type="search" id="q" aria-label="搜索目标" placeholder="搜索域名、IP 或国家" value="${esc(search)}"></div>
 <select id="kind" aria-label="目标类型">${options({"":"全部类型",...kinds},kind)}</select><select id="action" aria-label="规则动作">${options({"":"全部动作",...actions},action)}</select></div><div id="rows"></div>`,controls);
}
function table(head,rows,empty){
 return rows.length?`<div class="scroll"><table><thead><tr>${head.map(h=>`<th>${h}</th>`).join("")}</tr></thead><tbody>${rows.join("")}</tbody></table></div>`:`<div class="empty">${empty}</div>`;
}
function renderRows(){
 const found=view().rules.filter(r=>(!kind||r.kind===kind)&&(!action||r.action===action)&&
 (r.target+(r.kind==="country"?Rules.country(r.target):"")).toLowerCase().includes(search.trim().toLowerCase()));
 const pages=Math.max(1,Math.ceil(found.length/8));
 page=Math.min(page,pages);
 const cells=found.slice((page-1)*8,page*8).map(r=>`<tr>
 <td class="number">${r.priority}</td><td><button class="target" data-act="edit" data-key="${r.priority}"><span class="symbol ${r.kind}">${icon(r.kind)}</span>${esc(r.target)}${r.kind==="country"?`<em>${esc(Rules.country(r.target))}</em>`:""}</button></td>
 <td>${kinds[r.kind]}</td><td>${actionTag(r.action)}</td>
 <td>${tool("edit","编辑规则","edit",r.priority)}${tool("delete","删除规则","trash",r.priority)}</td></tr>`);
 $("rows").innerHTML=table(["优先级 ↑","匹配目标","目标类型","动作","操作"],cells,
 view().rules.length?`没有符合条件的规则 ${button("reset","清空筛选","","link")}`:"暂无规则，点击「添加规则」开始配置")+
 `<footer><span>共 ${found.length} 条规则</span><div class="buttons">${button("prev","","left","border","",page===1)}${page} / ${pages}${button("next","","right","border","",page===pages)}</div></footer>`;
}

function policyList(){
 const rows=policies.map(p=>`<tr><td><b>${esc(p.name)}</b></td><td>${scopes[p.scope]}</td><td class="wrap">${esc(targetOf(p))}</td><td>${p.active_revision?"v"+p.active_revision:"未发布"}</td><td>${button("select","查看规则","","link",p.id)}</td></tr>`);
 return panel("全部策略",table(["策略名称","范围","目标","生效版本","操作"],rows,"没有策略，请先新建策略。"));
}
function versionList(){
 const rows=policy.versions.map(v=>`<tr><td><b>v${v.revision}</b></td><td>${status(v)}</td><td>${stamp(v.created_at)}</td><td>${v.rules.length}</td><td>${button("version","查看","","link",v.id)}${button("copy","复制为草稿","","link",v.id)}</td></tr>`);
 return panel("策略版本",table(["版本","状态","创建时间","规则数","操作"],rows,"保存草稿后可在此查看各个版本。"));
}
function receiptList(){
 const rows=version.receipts.map(r=>`<tr><td class="wrap">${esc(r.node_id)}</td><td>${labels[r.state]}</td><td>${stamp(r.created_at)}</td><td class="wrap">${esc(r.error_code||"—")}</td></tr>`);
 return panel("回执详情",`<p>节点回执仅代表节点报告的配置状态，实际出口拦截需单独验证。</p>${version.digest?`<p class="wrap">SHA-256　${esc(version.digest)}</p>`:""}`+table(["节点","状态","上报时间","错误码"],rows,"所选版本暂无回执。"));
}
let submit;
const dlg=$("dialog");
const field=(name,label,attrs="",val="")=>`<label>${label}<input name="${name}" value="${esc(val)}" ${attrs}></label>`;
const select=(name,label,map,current)=>`<label>${label}<select name="${name}">${options(map,current)}</select></label>`;
const regionList={"":"未知地区",...Object.fromEntries(Rules.regions.map(c=>[c,c+" · "+Rules.country(c)]))};
const otp=()=>field("otp","动态验证码",'required inputmode="numeric" pattern="[0-9]{6}" maxlength="6" autocomplete="one-time-code" placeholder="6 位动态码"');
function modal(title,html,label,fn){
 submit=fn;
 dlg.innerHTML=`<form method="dialog"><div class="panelHead"><h2 id="dlgTitle">${title}</h2>${tool("close","关闭","x")}</div>
 <div class="body">${html}<div id="message" role="alert"></div></div>
 <footer>${button("close",label?"取消":"知道了","","border")}${label?`<button class="primary" type="submit">${label}</button>`:""}</footer></form>`;
 dlg.showModal();
}
function write(title,html,label,fn){
 modal(title,html+(session?`<p>此操作会写入真实管理端，请使用尚未用过的动态码。</p>${otp()}`:"<p>演示模式仅保存在此页面，刷新页面后重置。</p>"),label,fn);
}
function ruleDialog(r){
 const rules=view().rules;
 const type=r?.kind||"domain";
 const number=r?.priority??((rules.at(-1)?.priority??0)+10);
 modal(r?"编辑规则":"添加规则",select("kind","目标类型",kinds,type)+`<div id="valueBox"></div>`+select("action","动作",actions,r?.action)+field("priority","优先级",'required type="number" min="0" max="9007199254740991"',number)+"<p>数字越小越先匹配。同一版本内优先级不可重复。</p>","应用修改",f=>{
  const priority=Number(f.priority);
  if(rules.some(x=>x!==r&&x.priority===priority))throw Error("该优先级已被使用。");
  const target=Rules.canonical(f.kind,f.value);
  const updated=[...rules.filter(x=>x!==r),{priority,action:f.action,kind:f.kind,target}].sort((a,b)=>a.priority-b.priority);
  if(updated.length>1000)throw Error("最多添加 1000 条规则。");
  work={...view(),rules:updated};clearSearch();page=1+Math.floor(updated.findIndex(x=>x.priority===priority)/8);
 });
 const k=dlg.querySelector('[name="kind"]');
 k.onchange=()=>{
  const value=k.value===type?r?.target:"";
  $("valueBox").innerHTML=k.value==="country"?select("value","国家 / 地区",Object.fromEntries(Object.entries(regionList).slice(1)),value||"JP"):field("value","匹配目标",`required placeholder="${k.value==="network"?"192.0.2.0/24 或 IPv6":"example.com"}"`,value)+
  `<p>${k.value==="suffix"?"包含此域名及其所有子域。":k.value==="domain"?"可填写网址，仅匹配主机名。":"单 IP 自动转换为 /32 或 /128。"}</p>`;
 };
 k.onchange();
}
function probe(){
 modal("规则试算",field("host","主机名（可选）",'placeholder="ads.example.com"')+field("ip","实际连接 IP",'required placeholder="192.0.2.1"')+select("country","IP 所属国家或地区",regionList,"US")+"<p>只试算当前页面的规则。归属地由你提供，不查询 DNS 或 GeoIP。</p><output id='result'></output>","开始试算",f=>{
  $("result").innerHTML="";
  const r=Rules.probe(view(),f.host,f.ip.trim(),f.country);
  $("result").innerHTML=actionTag(r.action)+"　"+(r.unknown?"启用了国家规则，归属未知":r.hits.length?"命中优先级 "+r.hits.map(i=>i.priority).join("、"):"未命中，采用默认动作");
  return false;
 });
}
const route="/routing";
async function api(path,body,post=false){
 // 操作由 run 串行执行。仅在下一次请求前轮换，网络结果不明时不重放旧刷新令牌。
 if(session && path!=="/auth/refresh" && Date.now()+15000>=session.expires_at*1000){
  const refresh_token=session.refresh_token;
  if(!refresh_token)throw Error("登录已过期，请退出并重新登录。");
  session.refresh_token=null;
  session=await api("/auth/refresh",{refresh_token});
 }
 const headers={};
 if(session&&path!=="/auth/refresh")headers.Authorization="Bearer "+session.access_token;
 if(body)headers["Content-Type"]="application/json";
 const res=await fetch("/api/v1/admin"+path,{method:body||post?"POST":"GET",headers,body:body?JSON.stringify(body):undefined,credentials:"omit",redirect:"error",cache:"no-store",signal:AbortSignal.timeout(14000)});
 if(!res.ok){
  const messages={400:"请求参数不正确。",401:"凭证无效或动态码已用，请重试或重新登录。",403:"需要 routing.manage 权限。",404:"资源不存在，请刷新。",409:"版本已变更或名称重复，请刷新后再试。",413:"草稿内容过大。",429:"操作频繁，请稍后重试。"};
  throw Error(messages[res.status]||"管理端暂时不可用。");
 }
 const envelope=await res.json();
 if(envelope.code!=="ok")throw Error("接口返回异常。");
 return envelope.data;
}
async function readList(path){
 const values=[];
 for(;;){
  const rows=await api(path+(values.length?"?cursor="+encodeURIComponent(values.at(-1).id):""));
  if(!Array.isArray(rows)||rows.length&&rows.at(-1).id===values.at(-1)?.id)throw Error("分页数据异常。");
  values.push(...rows);
  if(rows.length<50)return values;
 }
}
async function selectPolicy(p,id){
 if(!p){policy=null;tab="policies";return;}
 const versions=session?await readList(route+"/policies/"+p.id+"/versions"):p.versions;
 const v=versions.find(x=>x.id===id)||versions.find(x=>x.revision===p.active_revision)||versions[0]||initial();
 if(session)v.receipts=v.published_at?await api(route+"/versions/"+v.id+"/receipts"):[];
 policy=p;policy.versions=versions;version=v;work=null;clearSearch();tab="rules";
}
async function refresh(id=policy?.id,vid=version?.id){
 const list=session?await readList(route+"/policies"):policies;
 await selectPolicy(list.find(p=>p.id===id)||list[0],vid);
 policies=list;
}
function account(){
 if(session)return modal("退出登录","<p>关闭当前管理员会话并返回演示工作区。</p>","退出登录",async()=>{
  try{await api("/auth/logout",undefined,true)}catch{toast("本地登录已清除，服务端会话撤销未确认。")}
  session=null;policies=demo();work=null;await selectPolicy(policies[0]);
 });
 if(!["http:","https:"].includes(location.protocol)||(!window.isSecureContext&&location.protocol!=="https:"))
  return modal("连接管理端","<p>请从同源的本机开发地址或 HTTPS 站点打开此页面，再登录管理端。离线打开时可使用演示工作区。</p>");
 modal("登录管理端","<p>连接当前站点的管理 API，登录后将显示真实策略。</p>"+field("email","管理员邮箱",'type="email" required autocomplete="username"')+field("password","密码",'type="password" required autocomplete="current-password"')+otp(),"登录",async f=>{
  const token=await api("/auth/login",{...f,device:"DTROS Panel"});
  session=token;
  try{await refresh("","");work=null}
  catch(e){try{await api("/auth/logout",undefined,true)}catch{}session=null;throw e}
 });
}
function newPolicy(){
 write("新建策略",field("name","策略名称",'required maxlength="80" placeholder="例如 研发组访问策略"')+select("scope","作用范围",scopes,"global")+`<div id="target"></div>`,"创建策略",async f=>{
  f.name=f.name.trim();
  if(!f.name||new TextEncoder().encode(f.name).length>80)throw Error("名称须为 1 至 80 字节。");
  if(session){
   const p=await api(route+"/policies",f);
   try{await refresh(p.id,"")}catch{toast("已创建策略，列表刷新失败，请手动刷新。")}
  }else{
   if(policies.some(p=>p.name===f.name))throw Error("策略名称重复。");
   const p={...f,id:crypto.randomUUID(),versions:[],target:f.target_id};
   policies.unshift(p);await selectPolicy(p);
  }
 });
 const s=dlg.querySelector('[name="scope"]');
 s.onchange=()=>{$("target").innerHTML=s.value==="global"?"":field("target_id",scopes[s.value]+" ID",'required placeholder="UUID" pattern="[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}"')};
}
function save(){
 write("保存草稿",`<p>${esc(policy.name)} · ${work.rules.length} 条规则 · 默认${actions[work.default_action]}。将生成一个新版本，发布前不改变当前生效策略。</p>`,"保存草稿",async f=>{
  const v={default_action:work.default_action,rules:work.rules};
  if(session){
   const body={default_action:v.default_action,rules:v.rules.map(({target,...r})=>({...r,value:target})),otp:f.otp};
   const result=await api(route+"/policies/"+policy.id+"/versions",body);
   work=null;
   try{await refresh(policy.id,result.version_id)}
   catch{toast("草稿已保存，列表刷新失败，请手动刷新。");return}
  }else{
   version={...v,id:crypto.randomUUID(),revision:(policy.versions[0]?.revision||0)+1,created_at:now(),receipts:[]};
   policy.versions.unshift(version);work=null;
  }
  toast("已保存草稿");
 });
}
function publish(){
 write("确认发布版本",`<p>${esc(policy.name)} · v${version.revision} · ${version.rules.length} 条规则 · 默认${actions[version.default_action]}</p><p class="wrap">${scopes[policy.scope]}范围 · ${esc(targetOf(policy))}</p><p>发布会切换生效版本。节点拉取后才可能应用配置，请单独核对回执和实际出口。</p>`,"确认发布",async f=>{
  if(session){
    await api(route+"/versions/"+version.id+"/publish",f);
    version.published_at=now();
    policy.active_revision=version.revision;
    try{await refresh()}catch{toast("版本已发布，回执刷新失败，请手动刷新。");return}
  }else{
    policy.active_revision=version.revision;
    version.published_at=now();
  }
  toast(session?"已发布，请核对节点回执。":"已在演示工作区模拟发布。");
 });
}

function help(){
 modal("路由管理指南",`<h3>01　选择策略</h3><p>通过「策略列表」切换全局、节点组、节点、套餐版本或订阅策略。多个生效策略同时适用时，一项拒绝即拒绝。</p>
 <h3>02　配置访问规则</h3><p>域名与后缀为一组，IP 与国家为另一组。每组按优先级升序匹配首条，任一组拒绝即拒绝。两组都未命中才使用默认动作。国家未知时，含国家规则的策略将拒绝访问。</p>
 <h3>03　保存与发布</h3><p>编辑先暂存在当前页面，保存草稿后需再确认发布。回滚时在版本历史中复制旧版为新草稿并重新发布。节点回执不代表出口拦截已验证。</p>
 <p>界面刷新或关闭后演示修改会被重置，真实环境的未保存内容也会丢失。</p>`);
}
async function run(fn){
 if(busy)return;
 busy=true;document.body.classList.add("busy");
 try{await fn()}catch(e){
  const msg=e.name==="TypeError"?"接口连接失败，请检查同源管理端。":e.name==="TimeoutError"?"请求超时，写入结果不确定，请先刷新核对。":e.message;
  if(dlg.open)$("message").textContent=msg;else toast(msg);
 }finally{busy=false;document.body.classList.remove("busy")}
}
dlg.addEventListener("cancel",e=>{if(busy)e.preventDefault()});
// close 事件异步派发。快速打开下一个对话框时，旧事件不能清空新表单。
dlg.addEventListener("close",()=>{
 if(dlg.open)return;
 dlg.replaceChildren();
 submit=null;
});
dlg.addEventListener("submit",e=>{
 e.preventDefault();
 run(async()=>{
  if(!submit)return;
  const data=Object.fromEntries(new FormData(e.target));
  $("message").textContent="";
  if(await submit(data)!==false){dlg.close();render()}
 });
});
document.addEventListener("input",e=>{
 if(!["q","kind","action"].includes(e.target.id))return;
 page=1;search=$("q").value;kind=$("kind").value;action=$("action").value;renderRows();
});
function requireClean(fn){
 if(!work)return fn();
 modal("放弃未保存的修改？","<p>继续后会丢失本地修改。也可以取消，再保存草稿。</p>","放弃修改",async()=>{work=null;await fn()});
}
document.addEventListener("click",e=>{
 const el=e.target.closest("button[data-act]");
 if(!el||busy)return;
 const {act,key}=el.dataset;
 if(act==="menu"){document.body.classList.toggle("menu");return}
 document.body.classList.remove("menu");
 const rule=()=>view().rules.find(r=>r.priority===+key);
 const versionByID=()=>policy.versions.find(v=>v.id===key);
 run(async()=>{
  if(work&&["new","account","switch","version","select","copy","refresh"].includes(act)){toast("请先保存草稿或放弃修改。");return}
  switch(act){
   case "close":dlg.close();return;
   case "help":return help();
   case "account":return account();
   case "probe":return probe();
   case "new":return newPolicy();
   case "switch":tab="policies";break;
   case "select":await selectPolicy(policies.find(p=>p.id===key));break;
   case "tab":if(work&&key==="policies"){toast("请先保存草稿或放弃修改。");return}tab=key;break;
   case "refresh":{const current=tab;await refresh();if(policy)tab=current;toast(session?"已刷新策略":"已刷新本地示例");break}
   case "reset":clearSearch();break;
   case "prev":page--;break;
   case "next":page++;break;
   case "edit":return ruleDialog(rule());
   case "add":return ruleDialog();
   case "save":return save();
   case "publish":return publish();
   case "discard":return requireClean(()=>{});
   case "settings":return modal("默认动作",select("action","规则均未命中时",actions,view().default_action),"应用修改",f=>{work={...view(),default_action:f.action};tab="rules"});
   case "delete":return modal("移除规则",`<p class="wrap">确认从本地草稿中移除 ${esc(rule().target)}？已发布版本不会改变。</p>`,"移除",()=>{work={...view(),rules:view().rules.filter(r=>r!==rule())}});
   case "version":await selectPolicy(policy,key);break;
   case "copy":work={...versionByID()};tab="rules";clearSearch();break;
  }
  render();
 });
});
window.addEventListener("beforeunload",e=>{if(work){e.preventDefault();e.returnValue=true}});
render();
})();
