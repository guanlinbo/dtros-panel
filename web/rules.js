"use strict";
// 与管理端的四类目标对齐。演示试算只使用用户输入，无 DNS 或 GeoIP 查询。
const Rules = (() => {
  const regions = "AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW".split(" ");
  const display = new Intl.DisplayNames(["zh-CN"], {type:"region"});
  const country = code => regions.includes(code) ? display.of(code) : code;
  function invalid() { throw new Error("请输入有效的 IPv4、IPv6 地址或 CIDR 网段。"); }
  function address(s) {
    if (!s.includes(":")) {
      const a = s.split(".");
      if (a.length !== 4 || !a.every(n => /^(0|[1-9]\d{0,2})$/.test(n) && Number(n) <= 255)) invalid();
      return a.map(Number);
    }
    if (!/^[a-fA-F\d:]+$/.test(s) || s.includes(":::")) invalid();
    const parts = s.split("::");
    const [left, right] = parts.map(x => x ? x.split(":") : []);
    const pad = 8 - left.length - (right || []).length;
    if (parts.length > 2 || (right ? pad < 1 : pad !== 0)) invalid();
    const groups = [...left,...Array(pad).fill("0"),...(right || [])];
    if (groups.some(x => !x || x.length > 4)) invalid();
    const a = groups.flatMap(x => [parseInt(x,16) >> 8,parseInt(x,16) & 255]);
    if (a.slice(0,10).every(n => !n) && a[10] === 255 && a[11] === 255) invalid();
    return a;
  }
  function network(value) {
    const [ip, prefix, ...other] = value.split("/");
    const bytes = address(ip);
    const bits = prefix ?? String(bytes.length*8);
    if (other.length || !/^(0|[1-9]\d{0,2})$/.test(bits) || +bits > bytes.length*8) invalid();
    const parts = bytes.map((n,i) => n & (255 << Math.max(0,Math.min(8,8*i+8-bits))));
    if (bytes.length===4) return parts.join(".")+"/"+bits;
    const hex = Array.from({length:8}, (_,i) => (parts[2*i]*256+parts[2*i+1]).toString(16));
    let best="",pos=0;
    for(let i=0;i<8;i++) {
      if(hex[i]!=="0")continue;
      let j=i;
      while(hex[j]==="0")j++;
      if(j-i>=2 && j-i>best.length){best="0".repeat(j-i);pos=i;}
      i=j;
    }
    const text=best ? hex.slice(0,pos).join(":")+"::"+hex.slice(pos+best.length).join(":") : hex.join(":");
    return text+"/"+bits;
  }
  function canonical(kind,value) {
    let s=value.trim();
    if (kind==="network") return network(s);
    if (kind==="country") {
      s=s.toUpperCase();
      if (!regions.includes(s)) throw new Error("请选择有效的国家或地区代码。");
      return s;
    }
    try {
      const qualified=/^https?:\/\//i.test(s);
      const raw=qualified?s.split("://")[1].split(/[/?#]/)[0]:s;
      if(!raw||/[%\\\s*@:/?#]/.test(raw))throw new Error();
      const host=new URL("https://"+raw).hostname.replace(/\.$/,"");
      if(host.length>253 || /^[\d.]+$/.test(host)||host.split(".").some(x=>!/^[a-z\d-]{1,63}$/.test(x)||x.startsWith("-")||x.endsWith("-")))throw new Error();
      return host;
    }catch{throw new Error("请输入有效域名或 HTTP(S) 网址，不含端口、通配符和用户信息。");}
  }
  function probe(version,host,ip,code){
    const name=host.trim()?canonical("domain",host):"";
    address(ip);
    const rules=version.rules;
    if(rules.some(r=>r.kind==="country")&&!regions.includes(code))
      return {action:"deny",hits:[],unknown:true};
    const domain=rules.find(r=>r.kind==="domain"?name===r.target:r.kind==="suffix"&&(name===r.target||name.endsWith("."+r.target)));
    const addr=rules.find(r=>r.kind==="country"?r.target===code:r.kind==="network"&&ip.includes(":")===r.target.includes(":")&&network(ip+"/"+r.target.split("/")[1])===r.target);
    const hits=[domain,addr].filter(Boolean);
    return {action:hits.length ? (hits.some(r=>r.action==="deny")?"deny":"allow") : version.default_action,hits};
  }
  return {regions,country,canonical,probe};
})();
// 独立页与管理工作区共用同一份目标规范化及试算逻辑。
globalThis.DTROSRules = Rules;
