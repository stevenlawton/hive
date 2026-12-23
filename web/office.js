const $=id=>document.getElementById(id);
const el=(tag,cls,text)=>{const n=document.createElement(tag);if(cls)n.className=cls;if(text!=null)n.textContent=text;return n};
const put=(n,text)=>{if(n.textContent!==text)n.textContent=text};
const classes=(n,list)=>{for(const [c,on] of Object.entries(list))n.classList.toggle(c,!!on)};
const ago=t=>{const s=Math.max(0,(Date.now()-new Date(t))/1000);return s<60?Math.round(s)+"s":s<3600?Math.round(s/60)+"m":Math.round(s/3600)+"h"};
const words={busy:"Working",waiting:"Needs you",shell:"Shell running",idle:"Idle",none:"No Claude"};
const stateOf=a=>!a?"none":a.waitingFor||a.state==="waiting"?"waiting":words[a.state]?a.state:"other";
const wordFor=a=>words[stateOf(a)]||a.state||"Unknown";
const isQuiet=s=>s.running&&Date.now()-new Date(s.lastActive)>15*60e3;
const plural=(n,word)=>n+" "+word+(n===1?"":"s");
const hash=s=>[...s].reduce((h,c)=>(h*31+c.charCodeAt(0))>>>0,7);
const pick=(list,key,salt)=>list[(hash(key+salt))%list.length];

const svgNS="http://www.w3.org/2000/svg";
function svg(w,h,cls){
  const n=document.createElementNS(svgNS,"svg");
  n.setAttribute("viewBox","0 0 "+w+" "+h);
  n.setAttribute("aria-hidden","true");
  if(cls)n.setAttribute("class",cls);
  return n;
}
function group(parent,cls){
  const g=document.createElementNS(svgNS,"g");
  g.setAttribute("class",cls);
  parent.append(g);
  return g;
}
function px(parent,fill,...rects){
  for(const [x,y,w,h] of rects){
    const r=document.createElementNS(svgNS,"rect");
    for(const [k,v] of Object.entries({x,y,width:w,height:h,fill}))r.setAttribute(k,v);
    parent.append(r);
  }
}

const shirts=["#3f7fd0","#c9542f","#3c9a63","#8a5cc2","#c79a2b","#2f9ca6","#c2507f","#6b7a8f"];
const hairs=["#2b1d14","#6a3f1f","#c98a3a","#8f8f95","#a8432a","#141419"];
const skins=["#f2c9a0","#d9a074","#a8714a","#7a4f33","#f6d8bb"];

function sprite(key,pose,fill){
  const s=svg(32,28,"sprite"),empty=pose==="none";
  px(s,"#4a4f63",[10,9,12,13]);
  if(!empty){
    const skin=pick(skins,key,"skin"),hair=pick(hairs,key,"hair"),shirt=pick(shirts,key,"shirt");
    const person=group(s,"person"),slump=pose==="idle"?3:0;
    px(person,shirt,[11,13+slump,10,9-slump]);
    px(person,skin,[12,6+slump,8,7]);
    px(person,hair,[11,4+slump,10,3],[11,7+slump,1,4],[20,7+slump,1,4]);
    if(pose==="idle")px(person,"#222",[13,10+slump,2,1],[17,10+slump,2,1]);
    else px(person,"#222",[13,9,2,2],[17,9,2,2]);
    if(pose==="waiting"){
      px(person,shirt,[21,9,2,7]);
      px(person,skin,[21,6,2,3]);
      px(person,"#222",[14,12,4,1]);
    }
  }
  px(s,"#9b6a3c",[2,19,28,3]);
  px(s,"#6f4826",[3,22,26,2],[3,24,2,4],[27,24,2,4]);
  const screen={busy:"#123524",shell:"#12243f",waiting:"#4a3208"}[pose]||"#1b1d22";
  px(s,"#c8ccd4",[1,10,10,8],[5,18,2,1]);
  px(s,screen,[2,11,8,6]);
  if(pose==="busy"||pose==="shell"){
    const code=group(s,"code");
    px(code,pose==="busy"?"#6fe39a":"#8fbcff",[3,11,4,1],[3,13,6,1]);
  }
  if(!empty){
    const skin=pick(skins,key,"skin"),shirt=pick(shirts,key,"shirt");
    px(s,"#d5d8df",[12,20,8,1]);
    if(pose!=="idle"){
      px(group(s,"tap"),shirt,[11,17,2,2]);
      px(group(s,"tap late"),shirt,[19,17,2,2]);
      px(s,skin,[12,19,2,1]);
      if(pose!=="waiting")px(s,skin,[18,19,2,1]);
    }
  }
  if(pose==="shell")px(s,"#e8e4da",[23,16,3,3],[26,17,1,1]);
  if(pose==="waiting"){
    const alert=group(s,"alert");
    px(alert,"#f0ad4e",[25,0,6,9]);
    px(alert,"#2b1d00",[27,1,2,4],[27,6,2,2]);
  }
  if(pose==="idle"){
    const zed=group(s,"zed");
    px(zed,"#8a8fa3",[23,3,5,1],[26,4,1,1],[25,5,1,1],[24,6,1,1],[23,7,5,1]);
  }
  if(pose==="other"||pose==="stuck"){
    const mark=group(s,"alert");
    px(mark,"#f0ad4e",[25,1,5,1],[29,2,1,2],[27,4,2,2],[27,7,2,2]);
  }
  if(fill!=null){
    px(s,"#7d828f",[26,12,5,7]);
    px(s,"#24262d",[27,13,3,5]);
    const h=Math.max(1,Math.round(Math.min(100,fill)/20));
    px(s,fill>80?"#e5644e":"#e8e4da",[27,18-h,3,h]);
  }
  return s;
}

function draw(desk,key,pose,fill){
  const sig=pose+"/"+(fill==null?"":Math.round(fill/20));
  if(desk.dataset.sig===sig)return;
  desk.dataset.sig=sig;
  desk.querySelector(".sprite").replaceWith(sprite(key,pose,fill));
}

function sync(parent,items,keyOf,make,update,animate){
  const old=new Map([...parent.children].filter(n=>!n.classList.contains("leaving")).map(n=>[n.dataset.key,n]));
  const nodes=items.map(item=>{
    const key=keyOf(item);
    let n=old.get(key);
    old.delete(key);
    if(!n){
      n=make(item);
      n.dataset.key=key;
      if(animate&&parent.isConnected)n.classList.add("arriving");
      n.addEventListener("animationend",e=>{if(e.target===n)n.classList.remove("arriving")});
    }
    update(n,item);
    return n;
  });
  old.forEach(n=>{
    if(!animate)return n.remove();
    n.classList.add("leaving");
    setTimeout(()=>n.remove(),700);
  });
  let at=parent.firstChild;
  for(const n of nodes){
    while(at&&at.classList.contains("leaving"))at=at.nextSibling;
    if(n===at)at=at.nextSibling;
    else parent.insertBefore(n,at);
  }
}

function desk(cls,onClick){
  const n=el("button","desk "+cls);
  n.type="button";
  const plate=el("span","plate");
  plate.append(el("b"),el("span","state"));
  const bubble=el("span","bubble");
  bubble.append(el("span"));
  n.append(bubble,svg(32,28,"sprite"),plate);
  n.onclick=onClick;
  return n;
}
function label(n,bubble,name,state){
  put(n.querySelector(".bubble span"),bubble);
  put(n.querySelector(".plate b"),name);
  put(n.querySelector(".state"),state);
}

function updateLead(n,p){
  const a=p.agent,state=stateOf(a);
  classes(n,{busy:state==="busy",waiting:state==="waiting",shell:state==="shell",idle:state==="idle",none:state==="none",other:state==="other"});
  draw(n,p.session,state,a&&a.ctxPct?a.ctxPct:null);
  const bubble=!a?"":state==="waiting"?a.waitingFor||"Waiting for you":state==="idle"?"":a.doing||"";
  label(n,bubble,p.label+(p.folded?" (folded)":""),wordFor(a));
}
function updateSub(n,s){
  const quiet=isQuiet(s);
  classes(n,{busy:!quiet,stuck:quiet});
  draw(n,s.id,quiet?"stuck":"busy",null);
  label(n,quiet?"Quiet "+ago(s.lastActive):(s.doing||"").split(":")[0],s.type,s.description.length>24?s.description.slice(0,23)+"…":s.description);
}

function makeBay(p){
  const n=el("div","bay"),lead=desk("lead",()=>show({session:n.dataset.key}));
  const done=el("button","done");
  done.type="button";
  done.onclick=()=>show({session:n.dataset.key});
  n.append(lead,el("div","subs"),done);
  return n;
}
function updateBay(n,p,animate){
  const [lead,subs,done]=n.children,all=p.subagents||[];
  updateLead(lead,p);
  const running=all.filter(s=>s.running).length;
  n.style.flexGrow=1+running;
  n.classList.toggle("crowded",running>1);
  sync(subs,all.filter(s=>s.running).sort((x,y)=>x.id.localeCompare(y.id)),s=>s.id,
    s=>desk("sub",()=>show({session:p.session,sub:s.id})),updateSub,animate);
  const finished=all.filter(s=>!s.running).length;
  done.hidden=!finished;
  put(done,"✓ "+finished+" finished");
}

function scenery(){
  const s=svg(22,15);
  px(s,"#5b4a36",[0,0,13,15]);
  px(s,"var(--sky)",[1,1,11,13]);
  px(s,"#3c4356",[2,8,2,6],[5,5,3,9],[9,9,2,5]);
  px(s,"#ffd772",[6,7,1,1],[6,10,1,1],[10,11,1,1],[2,10,1,1]);
  px(s,"#5b4a36",[6,1,1,4],[15,3,7,9],[16,2,5,11]);
  px(s,"#f4f1ea",[16,3,5,9]);
  px(s,"#222",[18,5,1,3],[19,7,1,1]);
  return s;
}
function makeRoom(){
  const n=el("section","room"),wall=el("div","wall");
  wall.append(el("h2"),el("small"),scenery());
  n.append(wall,el("div","bays"));
  return n;
}
function updateRoom(n,t,animate){
  const [wall,bays]=n.children;
  const running=t.panes.reduce((sum,p)=>sum+(p.subagents||[]).filter(s=>s.running).length,0);
  const busiest=t.panes.some(p=>(p.subagents||[]).some(s=>s.running));
  n.style.setProperty("--desks",busiest?5:Math.max(2,Math.min(t.panes.length,5)));
  put(wall.children[0],t.id);
  put(wall.children[1],[plural(t.panes.length,"pane"),running&&plural(running,"subagent"),t.active&&"on screen"].filter(Boolean).join(" · "));
  sync(bays,t.panes,p=>p.session,makeBay,(bay,p)=>updateBay(bay,p,animate),animate);
}

function paneDetail(p){
  const a=p.agent,n=el("div"),row=el("div","row");
  row.append(el("span","label",p.label+(p.folded?" (folded)":"")),el("span","badge "+stateOf(a),wordFor(a)));
  n.append(row);
  if(!a)return n;
  if(a.title)n.append(el("div","title",a.title));
  if(a.waitingFor)n.append(el("div","doing warn","Waiting on: "+a.waitingFor));
  if(a.doing)n.append(el("div","doing",(a.state==="busy"?"Now: ":"Last: ")+a.doing));
  if(a.said)n.append(el("div","said",a.said.replace(/\*\*|`/g,"")));
  n.append(el("div","meta",[wordFor(a).toLowerCase()+" for "+ago(a.since),a.model,a.ctxPct&&Math.round(a.ctxPct)+"% context",a.costUSD&&"$"+a.costUSD.toFixed(2)].filter(Boolean).join(" · ")));
  (p.subagents||[]).forEach(s=>n.append(subDetail(s)));
  return n;
}
function subDetail(s){
  const n=el("div","card");
  const head=el("div");
  head.append(el("b",null,(s.running?"● ":"✓ ")+s.type),document.createTextNode(" "+s.description));
  n.append(head);
  if(s.doing)n.append(el("div","doing",s.doing));
  const when=isQuiet(s)?"no activity for "+ago(s.lastActive)+", may be stuck":(s.running?"last activity ":"finished ")+ago(s.lastActive)+" ago";
  n.append(el("div",isQuiet(s)?"meta warn":"meta",[s.model,when].filter(Boolean).join(" · ")));
  return n;
}

let tabs=[],selected=null;
function renderSheet(){
  $("sheet").hidden=!selected;
  if(!selected)return;
  const pane=tabs.flatMap(t=>t.panes).find(p=>p.session===selected.session);
  const sub=pane&&selected.sub&&(pane.subagents||[]).find(s=>s.id===selected.sub);
  const body=!pane||selected.sub&&!sub?el("div","empty","This one has left the office."):sub?subDetail(sub):paneDetail(pane);
  const box=$("sheet").querySelector("section"),top=box.scrollTop;
  $("detail").replaceChildren(body);
  box.scrollTop=top;
}
function show(what){
  selected=what;
  renderSheet();
}
$("close").onclick=$("scrim").onclick=()=>show(null);
document.addEventListener("keydown",e=>{if(e.key==="Escape")show(null)});

function renderNeeds(){
  const waiting=tabs.flatMap(t=>t.panes.filter(p=>stateOf(p.agent)==="waiting").map(p=>({tab:t.id,p})));
  sync($("needs"),waiting,w=>w.p.session,w=>{
    const n=el("button");
    n.type="button";
    n.append(el("b"),el("span"));
    n.onclick=()=>show({session:n.dataset.key});
    return n;
  },(n,{tab,p})=>{
    put(n.children[0],tab+" · "+p.label+" needs you");
    put(n.children[1],p.agent.waitingFor?": "+p.agent.waitingFor:"");
  },false);
  document.title=(waiting.length?"("+waiting.length+") ":"")+"Hive Office";
}

let drawn=false;
function render(data){
  tabs=data.tabs;
  const hour=new Date().getHours();
  document.documentElement.style.setProperty("--sky",hour>=7&&hour<18?"#9fd0f5":"#1b2450");
  renderNeeds();
  const office=$("office");
  office.querySelector(":scope>.empty")?.remove();
  sync(office,tabs,t=>t.id,makeRoom,(room,t)=>updateRoom(room,t,drawn),false);
  if(!tabs.length)office.append(el("div","empty","No tabs open in hive."));
  drawn=true;
  renderSheet();
}

let last=0,timer;
async function tick(){
  clearTimeout(timer);
  try{
    const r=await fetch("/api/live",{cache:"no-store",signal:AbortSignal.timeout(8000)});
    const data=await r.json();
    if(!r.ok)throw new Error(data.error||r.statusText);
    render(data);
    last=Date.now();
    $("status").className="";
    put($("status"),"Updated "+new Date().toLocaleTimeString());
  }catch(e){
    $("status").className="lost";
    put($("status"),"Not updating: "+e.message+(last?" (showing "+ago(last)+" old data)":""));
  }
  if(!document.hidden)timer=setTimeout(tick,3000);
}
document.addEventListener("visibilitychange",()=>{if(!document.hidden)tick()});
tick();
