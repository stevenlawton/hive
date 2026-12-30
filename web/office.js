const $=id=>document.getElementById(id);
const el=(tag,cls,text)=>{const n=document.createElement(tag);if(cls)n.className=cls;if(text!=null)n.textContent=text;return n};
const put=(n,text)=>{if(n.textContent!==text)n.textContent=text};
const classes=(n,list)=>{for(const [c,on] of Object.entries(list))n.classList.toggle(c,!!on)};
const ago=t=>{const s=Math.max(0,(Date.now()-new Date(t))/1000);return s<60?Math.round(s)+"s":s<3600?Math.round(s/60)+"m":s<172800?Math.round(s/3600)+"h":Math.round(s/86400)+"d"};
const words={busy:"Working",waiting:"Needs you",shell:"Shell running",idle:"Idle",none:"No Claude"};
const onDialog=a=>!!(a.waitingFor||a.state==="waiting");
const loopRest=h=>h&&(h.gaveUp?"Loop stopped: "+h.gaveUp:h.wakeAt?"Asleep until "+new Date(h.wakeAt).toLocaleTimeString([],{hour:"2-digit",minute:"2-digit"}):"Starting");
const stateOf=a=>!a?"none":a.ping||onDialog(a)?"waiting":words[a.state]?a.state:"other";
const wordFor=a=>words[stateOf(a)]||a.state||"Unknown";
const isQuiet=s=>s.running&&Date.now()-new Date(s.lastActive)>15*60e3;
const plural=(n,word)=>n+" "+word+(n===1?"":"s");
const hash=s=>{
  let h=[...s].reduce((h,c)=>Math.imul(h^c.charCodeAt(0),16777619)>>>0,2166136261);
  h=Math.imul(h^h>>>16,2246822507)>>>0;
  return (h^h>>>13)>>>0;
};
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

const scarves=["#2f74d0","#c8362f","#2f8f57","#8a4fc2","#1996a3","#d2458a","#f4f1e6","#5b6b86"];
const kinds={
  honey:{head:"#ffcf33",body:"#241a0c",stripe:"#ffcf33",eye:"#241a0c"},
  bumble:{head:"#ffdf6b",body:"#241a0c",stripe:"#ffb000",eye:"#241a0c",tail:"#fffaf0",fuzzy:true},
  mason:{head:"#e8742c",body:"#7a2e12",stripe:"#f5a15a",eye:"#241a0c",fuzzy:true},
  carpenter:{head:"#4a46a0",body:"#1d1a45",stripe:"#6f6ad0",eye:"#ffffff"},
  jade:{head:"#3fc98a",body:"#0f5c46",stripe:"#8ff0bd",eye:"#062b1f"},
  banded:{head:"#e9e4d6",body:"#1c2633",stripe:"#57c7ee",eye:"#1c2633"},
  rose:{head:"#ff9ec4",body:"#7c2350",stripe:"#ffd1e4",eye:"#3a0d24"},
};
const extras=["none","hardhat","crown","bow","glasses","headphones","beanie","flower"];
const ink="#241a0c",wing="#dff1ff",wingEdge="#9cc4e4";

const look=key=>({kind:kinds[pick(Object.keys(kinds),key,"kind")],scarf:pick(scarves,key,"scarf"),extra:pick(extras,key,"extra")});

function wear(parent,extra,y){
  if(extra==="hardhat"){
    px(parent,"#ff7a1a",[13,2+y,6,1],[12,3+y,8,2],[10,5+y,12,1]);
    px(parent,"#fff1c9",[15,3+y,2,2]);
  }else if(extra==="crown"){
    px(parent,"#ffd21f",[12,3+y,8,2],[12,1+y,2,2],[15,0+y,2,3],[18,1+y,2,2]);
    px(parent,"#d92b4b",[15,3+y,2,1]);
  }else if(extra==="bow"){
    px(parent,"#e8365f",[17,2+y,3,4],[22,2+y,3,4],[20,3+y,2,2]);
  }else if(extra==="glasses"){
    px(parent,"#2b2b33",[12,7+y,4,1],[12,10+y,4,1],[12,8+y,1,2],[15,8+y,1,2],[16,8+y,1,1],[16,7+y,4,1],[16,10+y,4,1],[16,8+y,1,2],[19,8+y,1,2]);
    px(parent,"#dff6ff",[13,8+y,2,2],[17,8+y,2,2]);
    px(parent,"#2b2b33",[14,9+y,1,1],[17,9+y,1,1]);
  }else if(extra==="headphones"){
    px(parent,"#3a3d4a",[11,4+y,10,1],[10,5+y,1,3],[21,5+y,1,3]);
    px(parent,"#e5484d",[9,7+y,3,4],[20,7+y,3,4]);
  }else if(extra==="beanie"){
    px(parent,"#3c9a63",[12,3+y,8,2],[11,5+y,10,1]);
    px(parent,"#f4f1e6",[15,1+y,2,2]);
  }else if(extra==="flower"){
    px(parent,"#ffffff",[19,2+y,2,2],[17,4+y,2,2],[21,4+y,2,2],[19,6+y,2,2]);
    px(parent,"#ffb000",[19,4+y,2,2]);
  }
}

function walker(key,wild){
  const {kind,scarf:own,extra}=look(key),scarf=wild?kind.stripe:own;
  const s=svg(20,16,"walker"),bee=group(s,"flyer");
  const flap=group(bee,"flap");
  px(flap,wingEdge,[5,0,5,6],[10,2,4,4]);
  px(flap,wing,[6,1,3,5],[11,3,2,3]);
  px(bee,ink,[1,9,2,1]);
  px(bee,kind.body,[3,6,9,8],[4,5,7,10]);
  px(bee,kind.stripe,[5,5,2,10],[9,6,2,8]);
  if(kind.tail)px(bee,kind.tail,[3,6,2,8]);
  if(kind.fuzzy)px(bee,kind.body,[5,4,1,1],[8,4,2,1],[6,15,1,1],[9,15,1,1],[2,7,1,2],[2,11,1,2]);
  px(bee,scarf,[11,6,1,8]);
  px(bee,kind.head,[12,5,6,8]);
  px(bee,kind.eye,[15,7,2,3]);
  px(bee,ink,[14,3,1,2],[17,3,1,2],[13,2,1,1],[18,2,1,1],[6,15,1,1],[10,15,1,1]);
  if(!wild&&extra!=="none"){
    const colour={hardhat:"#ff7a1a",crown:"#ffd21f",bow:"#e8365f",glasses:"#2b2b33",headphones:"#e5484d",beanie:"#3c9a63",flower:"#ffffff"}[extra];
    if(extra==="glasses")px(bee,colour,[14,6,4,1],[14,10,4,1],[14,7,1,3],[17,7,1,3]);
    else if(extra==="headphones")px(bee,colour,[12,7,3,4],[13,4,4,1]);
    else px(bee,colour,[13,4,4,2],[14,3,2,1]);
  }
  return s;
}

function doorway(){
  const s=svg(18,20,"door");
  px(s,"#7a4d0e",[6,1,6,1],[4,2,10,2],[2,4,14,4],[1,8,16,6],[0,14,18,6]);
  px(s,"#f7cd5a",[6,2,6,2],[3,5,12,2],[2,9,14,2],[2,12,14,2],[1,15,16,4]);
  px(s,"#2b1a05",[7,13,4,1],[6,14,6,6]);
  return s;
}

function cell(s){
  px(s,"var(--cell-edge)",[10,0,12,1],[7,1,18,2],[4,3,24,2],[2,5,28,19],[4,24,24,2],[7,26,18,1],[10,27,12,1]);
  px(s,"var(--cell)",[10,2,12,1],[7,3,18,2],[4,5,24,19],[7,24,18,1],[10,25,12,1]);
}

function sprite(key,pose,fill){
  const s=svg(32,28,"sprite"),empty=pose==="none";
  cell(s);
  if(!empty){
    const {kind,scarf,extra}=look(key);
    s.style.setProperty("--d",-(hash(key)%2000)+"ms");
    const person=group(s,"person"),slump=pose==="idle"?3:0,y=slump;
    const wings=group(person,"wings");
    px(wings,wingEdge,[5,6+y*2,7,7],[4,7+y*2,1,4],[20,6+y*2,7,7],[27,7+y*2,1,4]);
    px(wings,wing,[6,7+y*2,5,5],[21,7+y*2,5,5]);
    px(person,kind.body,[10,13+y,12,9-y]);
    px(person,kind.stripe,[11,14+y,10,2],[11,18+y,10,2]);
    if(kind.tail)px(person,kind.tail,[10,17+y,12,1]);
    if(kind.fuzzy)px(person,kind.body,[9,13+y,1,2],[22,13+y,1,2],[9,17+y,1,2],[22,17+y,1,2],[10,11+y,1,2],[21,11+y,1,2]);
    px(person,scarf,[11,12+y,10,2],[19,14+y,2,3]);
    px(person,kind.head,[12,5+y,8,1],[11,6+y,10,6]);
    if(kind.fuzzy)px(person,kind.head,[10,8+y,1,2],[21,8+y,1,2],[14,4+y,1,1],[17,4+y,1,1]);
    px(group(person,"feeler"),"var(--antenna)",[12,2+y,2,1],[13,3+y,1,2]);
    px(group(person,"feeler late"),"var(--antenna)",[18,2+y,2,1],[18,3+y,1,2]);
    if(pose==="idle")px(person,kind.eye,[13,9+y,2,1],[17,9+y,2,1]);
    else px(group(person,"eyes"),kind.eye,[13,8,2,2],[17,8,2,2]);
    wear(person,extra,y);
    if(pose==="waiting"){
      px(person,ink,[21,13,2,3]);
      const arm=group(person,"arm");
      px(arm,ink,[23,8,2,6]);
      px(arm,kind.head,[23,6,2,2]);
      px(person,kind.eye,[15,11,2,1]);
    }
  }
  px(s,"#b9791c",[2,19,28,3]);
  px(s,"#f2bd3c",[2,19,28,1]);
  px(s,"#7a4d0e",[3,22,26,2],[3,24,2,4],[27,24,2,4]);
  const screen={busy:"#123524",shell:"#12243f",waiting:"#4a0f1c"}[pose]||"#1b1d22";
  px(s,"#c8ccd4",[1,10,10,8],[5,18,2,1]);
  px(s,screen,[2,11,8,6]);
  if(pose==="busy"||pose==="shell"){
    const code=group(s,"code");
    px(code,pose==="busy"?"#6fe39a":"#8fbcff",[3,11,4,1],[3,13,6,1]);
  }
  if(!empty){
    px(s,"#d5d8df",[12,20,8,1]);
    if(pose!=="idle"){
      const hands=group(s,"hands");
      px(group(hands,"tap"),ink,[11,17,2,3]);
      px(group(hands,"tap late"),ink,[19,17,2,3]);
    }
  }
  if(pose==="busy")for(const [i,x] of [3,6,9].entries())px(group(s,"pollen p"+i),"#ffc21f",[x,8,1,1]);
  if(pose==="shell"){
    px(s,"#e8e4da",[23,16,3,3],[26,17,1,1]);
    for(const [i,x] of [23,25].entries())px(group(s,"steam p"+i),"var(--idle)",[x,13,1,2]);
  }
  if(pose==="waiting"){
    const alert=group(s,"alert");
    px(alert,"#e0294a",[25,0,7,10]);
    px(alert,"#fff",[27,1,3,5],[27,7,3,2]);
  }
  if(pose==="idle"){
    px(group(s,"zed p0"),"var(--idle)",[22,6,3,1],[23,7,1,1],[22,8,3,1]);
    px(group(s,"zed p1"),"var(--idle)",[25,2,4,1],[27,3,1,1],[26,4,1,1],[25,5,4,1]);
  }
  if(pose==="other"||pose==="stuck"){
    const mark=group(s,"alert");
    px(mark,"#e0294a",[25,1,5,1],[29,2,1,2],[27,4,2,2],[27,7,2,2]);
  }
  if(fill!=null){
    const full=fill>80,h=honeyLevel(fill);
    px(s,full?"#e0294a":"#7a4d0e",[26,11,5,2]);
    px(s,"#cfe3ee",[25,13,7,7]);
    px(s,"#fff8e2",[26,13,5,6]);
    px(s,full?"#c2341f":"#e89b0c",[26,19-h,5,h]);
    px(group(s,"bubbling"),"#fff3c4",[28,18,1,1]);
  }
  return s;
}

const honeyLevel=fill=>Math.max(1,Math.round(Math.min(100,fill)/100*6));

function draw(desk,key,pose,fill){
  const sig=pose+"/"+(fill==null?"":honeyLevel(fill)+"/"+(fill>80));
  if(desk.dataset.sig===sig)return;
  desk.dataset.sig=sig;
  desk.querySelector(".sprite").replaceWith(sprite(key,pose,fill));
}

function sync(parent,items,keyOf,make,update,moves){
  const old=new Map([...parent.children].map(n=>[n.dataset.key,n]));
  const nodes=items.map(item=>{
    const key=keyOf(item);
    let n=old.get(key);
    old.delete(key);
    if(!n){
      n=make(item);
      n.dataset.key=key;
      moves?.arrive(n);
    }
    update(n,item);
    return n;
  });
  old.forEach(n=>{
    moves?.depart(n);
    n.remove();
  });
  let at=parent.firstChild;
  for(const n of nodes){
    if(n===at)at=at.nextSibling;
    else parent.insertBefore(n,at);
  }
}

function desk(cls,onClick){
  const n=el("button","desk "+cls);
  n.type="button";
  const bubble=el("span","bubble"),plate=el("span","plate");
  bubble.append(el("span"));
  plate.append(el("b"),el("span","state"),el("span","about"),el("span","marks"));
  const gauge=el("span","gauge");
  gauge.append(el("b"),el("span"));
  n.append(bubble,svg(32,28,"sprite"),plate,gauge);
  n.onclick=onClick;
  return n;
}
function label(n,bubble,name,state,about){
  put(n.querySelector(".bubble span"),bubble);
  put(n.querySelector(".plate b"),name);
  put(n.querySelector(".state"),state);
  put(n.querySelector(".about"),about);
}

const reactions=[];
function updateLead(n,p){
  const a=p.agent,state=stateOf(a),was=n.dataset.state;
  n.dataset.state=state;
  if(was&&was!==state&&lively())reactions.push(()=>react(n,was,state));
  classes(n,{busy:state==="busy",waiting:state==="waiting",shell:state==="shell",idle:state==="idle",none:state==="none",other:state==="other"});
  draw(n,p.session,state,a&&a.ctxPct?a.ctxPct:null);
  const bubble=!a?"":state==="waiting"?a.ping||a.waitingFor||"Waiting for you":state==="idle"?"":a.doing||"";
  const since=a&&state!=="busy"?" "+ago(a.since):"";
  const name=p.label+(p.folded?" (folded)":""),title=a&&a.title;
  const h=p.hiveLoop,word=a?wordFor(a)+since:h?loopRest(h):wordFor(a);
  label(n,bubble,title||h&&h.start||name,word,(title||h)&&name.startsWith("wt:")?name:"");
  updateMarks(n.querySelector(".marks"),a,h);
  updateGauge(n,a,a?(a.tokens||0)+(a.subTokens||0):0);
}

const amount=n=>n>=1e9?(n/1e9).toFixed(1)+"B":n>=1e6?(n/1e6).toFixed(1)+"M":n>=1e3?Math.round(n/1e3)+"k":String(n);
function updateGauge(n,x,burned){
  const [ctx,spent]=n.querySelector(".gauge").children;
  put(ctx,!x?"":x.ctxPct?Math.round(x.ctxPct)+"% ctx":x.ctxTokens?amount(x.ctxTokens)+" ctx":"");
  ctx.classList.toggle("warn",!!x&&x.ctxPct>80);
  put(spent,burned?amount(burned)+" burned":"");
}
const until=t=>{const s=Math.max(0,(new Date(t)-Date.now())/1000);return s<60?"<1m":s<3600?Math.round(s/60)+"m":Math.round(s/3600)+"h"};
const loopWord=l=>l.running?"Looping now":l.next?"Loops in "+until(l.next):"Loops "+l.every;
function flag(){
  const s=svg(9,9,"icon");
  px(s,"currentColor",[1,0,1,9],[2,1,6,4]);
  return s;
}
function cycle(){
  const s=svg(9,9,"icon");
  px(s,"currentColor",[2,1,4,1],[1,2,1,4],[6,0,1,3],[7,1,1,1],[3,7,4,1],[7,3,1,4],[2,6,1,3],[1,7,1,1]);
  return s;
}
function mark(cls,icon,text){
  const n=el("span","mark "+cls);
  n.append(icon,el("span",null,text));
  return n;
}
function updateMarks(box,a,h){
  const goal=a&&a.goal,loop=a&&a.loop;
  const sig=JSON.stringify([h&&h.start,goal&&goal.condition,loop&&[loopWord(loop),loop.running]]);
  if(box.dataset.sig===sig)return;
  box.dataset.sig=sig;
  box.replaceChildren(...[
    h&&mark("hive",cycle(),"Hive loop"),
    goal&&mark("goal",flag(),goal.condition),
    loop&&mark("loop"+(loop.running?" running":""),cycle(),loopWord(loop)),
  ].filter(Boolean));
}
function pursuitDetail(a){
  const rows=[];
  if(a.goal){
    const n=el("div","pursuit goal");
    n.append(mark("goal",flag(),"Goal"),el("div",null,a.goal.condition));
    if(a.goal.reason)n.append(el("div","meta","Not met yet: "+a.goal.reason));
    rows.push(n);
  }
  if(a.loop){
    const n=el("div","pursuit loop");
    n.append(mark("loop"+(a.loop.running?" running":""),cycle(),loopWord(a.loop)));
    if(a.loop.why)n.append(el("div",null,a.loop.why));
    rows.push(n);
  }
  return rows;
}
function updateSub(n,s){
  const quiet=isQuiet(s);
  classes(n,{busy:!quiet,stuck:quiet});
  draw(n,s.id,quiet?"stuck":"busy",null);
  updateGauge(n,s,s.tokens);
  label(n,quiet?"Quiet "+ago(s.lastActive):(s.doing||"").split(":")[0],s.description,quiet?"Quiet "+ago(s.lastActive):"",s.type==="general-purpose"?"":s.type);
}

const calm=matchMedia("(prefers-reduced-motion:reduce)");
const walks=new WeakMap();
const spot=(room,n)=>{
  const r=room.getBoundingClientRect(),b=n.getBoundingClientRect();
  return {x:b.left-r.left+b.width/2-22,y:b.top-r.top+b.height/2-18};
};
const at=(p,extra="")=>({transform:"translate("+p.x+"px,"+p.y+"px)"+extra});
const rand=(min,max)=>min+Math.random()*(max-min);
const lively=()=>drawn&&!document.hidden&&!calm.matches;
function flight(from,to){
  const dx=to.x-from.x,dy=to.y-from.y,length=Math.hypot(dx,dy)||1,lift=Math.min(70,length/3);
  return Array.from({length:17},(_,i)=>{
    const t=i/16,arc=Math.sin(Math.PI*t)*lift,wobble=Math.sin(t*Math.PI*6)*7*(1-t);
    return at({x:from.x+dx*t-dy/length*wobble,y:from.y+dy*t+dx/length*wobble-arc});
  });
}
function fly(layer,node,frames,duration,done){
  layer.append(node);
  const move=node.animate(frames,{duration,fill:"both",easing:"ease-in-out"});
  move.onfinish=move.oncancel=()=>{
    node.remove();
    done?.();
  };
  return move;
}
function walk(room,key,from,to,done){
  const w=walker(key);
  w.classList.toggle("left",to.x<from.x);
  const duration=Math.min(2200,Math.max(900,Math.hypot(to.x-from.x,to.y-from.y)*5));
  return fly(room.querySelector(".walkers"),w,flight(from,to),duration,done);
}
function leave(room,key,from,door){
  const w=walk(room,key,from,door,()=>room.querySelector(".door").animate(
    [{transform:"scale(1)"},{transform:"scale(1.25,.8)"},{transform:"scale(.9,1.1)"},{transform:"scale(1)"}],{duration:350}));
  px(w.effect.target.querySelector(".flyer"),"#e89b0c",[8,14,4,2],[9,13,2,1]);
}

function burst(room,desk){
  const centre=spot(room,desk.querySelector(".sprite")),layer=room.querySelector(".walkers");
  for(let i=0;i<10;i++){
    const angle=i/10*Math.PI*2,reach=rand(45,85),drop=el("i","spark");
    const out={x:centre.x+18+Math.cos(angle)*reach,y:centre.y+12+Math.sin(angle)*reach};
    fly(layer,drop,[at({x:centre.x+18,y:centre.y+12}," scale(.4)"),at(out," scale(1.3) rotate(120deg)"),{...at({x:out.x,y:out.y+30}," scale(0)"),opacity:0}],rand(700,1100));
  }
}
function react(desk,was,now){
  const room=desk.closest(".room"),bee=desk.querySelector(".person");
  if(!room||!bee)return;
  const move=(frames,duration)=>bee.animate(frames.map(transform=>({transform,transformOrigin:"50% 50%"})),{duration,easing:"ease-in-out"});
  if(was==="busy"&&now==="idle"){
    burst(room,desk);
    move(["none","translateY(-9px) rotate(180deg)","rotate(360deg)","scale(1.15,.85)","none"],1100);
  }else if(was==="waiting"&&now==="busy"){
    move(["none","translateY(-8px) scale(.92,1.1)","scale(1.12,.86)","translateY(-4px)","none"],700);
  }
}

function drip(room){
  const wall=room.querySelector(".wall"),drop=el("i","drip ambient");
  const x=rand(20,room.clientWidth-20),y=wall.offsetHeight+4,fall=Math.max(40,room.clientHeight-y-20);
  fly(room.querySelector(".walkers"),drop,[
    at({x,y}," scale(.3)"),{...at({x,y:y+8}," scale(1,1.3)"),offset:.45},{...at({x,y:y+fall},""),opacity:0}],2600);
}
function visitor(room){
  const w=walker(String(Math.random()),true),width=room.clientWidth,flip=Math.random()<.5;
  const y=rand(50,Math.max(60,room.clientHeight-60));
  w.classList.add("wild","ambient");
  w.classList.toggle("left",flip);
  const from={x:flip?width+10:-40,y},to={x:flip?-40:width+10,y:y+rand(-60,60)};
  fly(room.querySelector(".walkers"),w,flight(from,to),rand(3500,5500));
}
setInterval(()=>{
  if(!lively())return;
  const rooms=[...document.querySelectorAll(".room")].filter(r=>{
    const box=r.getBoundingClientRect();
    return box.bottom>0&&box.top<innerHeight;
  });
  if(!rooms.length||document.querySelectorAll(".ambient").length>2)return;
  const room=rooms[Math.floor(Math.random()*rooms.length)];
  if(Math.random()<.6)drip(room);
  else visitor(room);
},1800);
function swarm(){
  if(calm.matches)return;
  const layer=$("swarm");
  if(layer.children.length)return;
  for(let i=0;i<16;i++){
    const w=walker("swarm"+i,i%3>0),y=rand(0,innerHeight-40),flip=i%2>0;
    w.classList.toggle("left",flip);
    const from={x:flip?innerWidth+rand(0,200):-rand(40,240),y},to={x:flip?-60:innerWidth+20,y:y+rand(-200,200)};
    fly(layer,w,flight(from,to),rand(1400,2600));
  }
}
document.querySelector("h1").onclick=swarm;

function makeBay(p){
  const n=el("div","bay"),lead=desk("lead",()=>show({session:n.dataset.key}));
  const done=el("button","done");
  done.type="button";
  done.onclick=()=>show({session:n.dataset.key});
  n.append(lead,el("div","subs"),done);
  return n;
}
function updateBay(n,p,moves){
  const [lead,subs,done]=n.children,all=p.subagents||[];
  updateLead(lead,p);
  const running=all.filter(s=>s.running).sort((x,y)=>x.id.localeCompare(y.id));
  n.style.flexGrow=1+running.length;
  n.classList.toggle("crowded",running.length>1);
  sync(subs,running,s=>s.id,s=>desk("sub",()=>show({session:p.session,sub:s.id})),updateSub,moves);
  const finished=all.length-running.length;
  done.hidden=!finished;
  put(done,"✓ "+finished+" finished");
}

function makeRoom(){
  const n=el("section","room"),wall=el("div","wall"),board=el("button","board");
  board.type="button";
  board.onclick=()=>show({board:n.dataset.key});
  const name=el("h2");
  name.onclick=()=>show({repo:n.dataset.key});
  wall.append(doorway(),name,el("small"),board);
  n.append(wall,el("div","bays"),el("div","walkers"));
  return n;
}
function updateBoard(board,data){
  board.hidden=!data;
  if(!data)return;
  const shown=(data.tasks||[]).slice(0,2);
  const sig=JSON.stringify([data.error,data.open,shown]);
  if(board.dataset.sig===sig)return;
  board.dataset.sig=sig;
  board.replaceChildren(el("b",null,data.error||plural(data.open,"open task")),...shown.map(t=>el("span",t.claimed?"claimed":null,(t.claimed?"▶ ":"• ")+t.subject)));
}
function updateRoom(n,t,walking){
  const [wall,bays]=n.children,[,name,count,board]=wall.children;
  const running=t.panes.reduce((sum,p)=>sum+(p.subagents||[]).filter(s=>s.running).length,0);
  const waiting=t.panes.some(p=>stateOf(p.agent)==="waiting");
  n.style.setProperty("--desks",running?5:Math.max(2,Math.min(t.panes.length,5)));
  n.classList.toggle("quiet",t.panes.length===1&&!running&&!waiting);
  put(name,t.id);
  put(count,[plural(t.panes.length,"pane"),running&&plural(running,"subagent"),t.active&&"on screen"].filter(Boolean).join(" · "));
  updateBoard(board,t.board);
  const arrived=[],left=[];
  const moves=walking?{
    arrive:d=>{if(d.classList.contains("sub"))arrived.push(d)},
    depart:d=>{
      if(!d.classList.contains("sub"))return;
      walks.get(d)?.cancel();
      left.push({key:d.dataset.key,from:spot(n,d)});
    },
  }:null;
  sync(bays,t.panes,p=>p.session,makeBay,(bay,p)=>updateBay(bay,p,moves),moves);
  return ()=>{
    const door=spot(n,wall.firstChild);
    left.forEach(d=>leave(n,d.key,d.from,door));
    arrived.forEach(d=>{
      d.classList.add("away");
      walks.set(d,walk(n,d.dataset.key,door,spot(n,d),()=>d.classList.remove("away")));
    });
  };
}

function boardDetail(t){
  const n=el("div"),{error,open,url,tasks=[]}=t.board;
  head(t.id+": "+(error||plural(open,"open task")));
  tasks.forEach(task=>n.append(el("div","card"+(task.claimed?" claimed":""),(task.claimed?"▶ In progress: ":"")+task.subject)));
  if(error)return n;
  const more=open-tasks.length,link=el("a",null,more>0?"and "+more+" more in the backlog":"Open the backlog");
  link.href=url||"/";
  const last=el("div","meta");
  last.append(link);
  n.append(last);
  return n;
}
function paneDetail(p){
  const a=p.agent,n=el("div");
  const name=p.label+(p.folded?" (folded)":"");
  const h=p.hiveLoop;
  head(a&&a.title||h&&h.start||name,stateOf(a),!a&&h?loopRest(h):wordFor(a));
  const loopTools=()=>{
    const row=actions(actionButton(h.wakeAt||h.gaveUp?"Wake now":"Start fresh",{action:"loop-wake",session:p.session},"start it fresh"),
      actionButton("Stop loop",{action:"loop-stop",session:p.session},"stop the loop"));
    row.classList.add("pair");
    return row;
  };
  if(h)n.append(el("div","doing","Hive loop: "+h.start));
  if(!a){
    if(h)n.append(loopTools());
    return n;
  }
  if(a.ping)n.append(el("div","doing warn","Ping: "+a.ping));
  if(a.waitingFor&&!popupOpen(a))n.append(el("div","doing warn","Waiting on: "+a.waitingFor));
  if(a.screen&&onDialog(a))n.append(el("pre","screen",a.screen));
  const said=a.full||(asks(a)?"":a.said);
  if(said)n.append(el("div","said",said.replace(/\*\*|`/g,"")));
  if(!asks(a)&&!popupOpen(a)){
    if(a.doing)n.append(el("div","doing",(a.state==="busy"?"Now: ":"Last: ")+a.doing));
  }
  n.append(...pursuitDetail(a));
  (p.subagents||[]).forEach(s=>n.append(subDetail(s)));
  const facts=el("div","facts");
  facts.append(el("div",null,wordFor(a)+" for "+ago(a.since)+(a.ctxPct?", "+Math.round(a.ctxPct)+"% of its memory used":"")),
    el("div",null,[a.title&&name,a.model,a.tokens&&amount(a.tokens+(a.subTokens||0))+" tokens",a.costUSD&&"$"+a.costUSD.toFixed(2)].filter(Boolean).join(", ")));
  const tools=h?loopTools():actions(actionButton("Restart Claude",{action:"restart",session:p.session},"restart"),
    actionButton("Put to sleep",{action:"sleep",session:p.session},"sleep this session"));
  tools.classList.add("pair");
  n.append(facts,tools);
  return n;
}
const popupOpen=a=>!!(a&&a.popup&&a.asking&&onDialog(a));
function subDetail(s){
  const n=el("div","card");
  const head=el("div");
  head.append(el("b",null,(s.running?"● ":"✓ ")+s.type),document.createTextNode(" "+s.description));
  n.append(head);
  if(s.doing)n.append(el("div","doing",s.doing));
  const when=isQuiet(s)?"no activity for "+ago(s.lastActive)+", may be stuck":(s.running?"last activity ":"finished ")+ago(s.lastActive)+" ago";
  n.append(el("div",isQuiet(s)?"meta warn":"meta",[s.model,s.tokens&&amount(s.tokens)+" tokens burned",when].filter(Boolean).join(" · ")));
  return n;
}

let tabs=[],selected=null,drawn=false,opened=false;
if(window.HiveApp)document.documentElement.classList.add("has-bar");
const drafts=new Map(),notes=new Map(),picks=new Map();
let saying=null,sending=false;
const key=()=>localStorage.getItem("hiveKey");
function renderSay(){
  const pane=selected&&selected.session&&!selected.sub&&tabs.flatMap(t=>t.panes).find(p=>p.session===selected.session);
  const agent=pane&&!/^(hive|kl)-rc-/.test(pane.session)&&pane.agent,form=$("say");
  form.hidden=!agent;
  if(!agent)return;
  if(saying!==pane.session){
    saying=pane.session;
    $("text").value=drafts.get(saying)||"";
  }
  const paired=!!key(),dialog=onDialog(agent),popup=popupOpen(agent);
  renderPopups(popup?agent:null,paired);
  $("code").hidden=paired;
  $("text").hidden=!paired||dialog;
  $("send").hidden=paired&&dialog&&!popup;
  $("send").disabled=sending||popup&&paired&&!answersFor(agent);
  $("text").placeholder="Reply to "+(agent.title||pane.label);
  const asking=asks(agent);
  $("ask").hidden=!asking;
  if(asking){
    put($("question"),agent.ask);
    put($("about"),agent.full?"":agent.about||"");
    $("yes").hidden=!paired||!yesOrNo(agent.ask);
    $("yes").disabled=sending;
  }
  put($("send"),!paired?"Pair this device":popup?"Send answer":"Send");
  put($("sayNote"),!paired?notes.get(saying)||"Run hive pair on your computer to get a code.":dialog&&!popup?"Claude is waiting on a dialog. Answer it at the desk.":notes.get(saying)||"");
}
const pickFor=(id,q)=>{
  const k=id+"\n"+q.question;
  if(!picks.has(k))picks.set(k,{labels:new Set(),other:""});
  return picks.get(k);
};
function answersFor(a){
  const out={};
  for(const q of a.popup){
    const p=pickFor(a.asking,q),chosen=q.choices.map(c=>c.label).filter(l=>p.labels.has(l));
    if(p.other.trim())chosen.push(p.other.trim());
    if(!chosen.length)return null;
    out[q.question]=chosen.join(", ");
  }
  return out;
}
function renderPopups(a,paired){
  const box=$("popups"),shown=a?a.asking+(paired?" paired":""):"";
  if(box.dataset.shown===shown)return;
  box.dataset.shown=shown;
  box.replaceChildren(...(a?a.popup.map(q=>popupView(a.asking,q,paired)):[]));
}
function popupView(id,q,paired){
  const n=el("div","popup"),p=pickFor(id,q),other=el("input"),buttons=[];
  const mark=()=>buttons.forEach(([b,label])=>b.setAttribute("aria-pressed",p.labels.has(label)));
  n.append(el("p",null,q.question));
  if(q.multi)n.append(el("div","meta","Pick any that apply"));
  q.choices.forEach(c=>{
    const b=el("button","choice");
    b.type="button";
    b.disabled=!paired;
    b.append(el("b",null,c.label));
    if(c.description)b.append(el("span","meta",c.description));
    b.onclick=()=>{
      const had=p.labels.has(c.label);
      if(!q.multi){p.labels.clear();p.other=other.value=""}
      if(had)p.labels.delete(c.label);else p.labels.add(c.label);
      mark();
      renderSay();
    };
    buttons.push([b,c.label]);
    n.append(b);
  });
  other.placeholder="Something else";
  other.setAttribute("aria-label","Something else: "+q.question);
  other.value=p.other;
  other.hidden=!paired||id.startsWith("screen-");
  other.oninput=()=>{
    p.other=other.value;
    if(!q.multi&&p.other)p.labels.clear();
    mark();
    renderSay();
  };
  n.append(other);
  if(q.more)n.append(el("div","meta","More choices at the desk"));
  mark();
  return n;
}
async function post(path,body,wait=12000){
  const headers={"Content-Type":"application/json"};
  if(key())headers.Authorization="Bearer "+key();
  const r=await fetch(path,{method:"POST",headers,body:JSON.stringify(body),signal:AbortSignal.timeout(wait)});
  const data=await r.json().catch(()=>({}));
  if(r.status===401)localStorage.removeItem("hiveKey");
  if(!r.ok)throw new Error(data.error||r.statusText);
  return data;
}
$("text").oninput=()=>drafts.set(saying,$("text").value);
$("yes").onclick=()=>{
  $("text").value="Yes";
  $("say").requestSubmit();
};
$("say").onsubmit=async e=>{
  e.preventDefault();
  const session=saying,text=$("text").value.trim();
  const to=tabs.flatMap(t=>t.panes).find(p=>p.session===session);
  const popup=key()&&popupOpen(to?.agent),answers=popup&&answersFor(to.agent);
  if(sending||key()&&!(popup?answers:text))return;
  sending=true;
  notes.set(session,"Sending…");
  renderSay();
  try{
    if(!key()){
      localStorage.setItem("hiveKey",(await post("/api/pair",{code:$("code").value.trim()})).key);
      $("code").value="";
      notes.set(session,"Paired.");
    }else{
      if(popup)await post("/api/answer",{session,id:to.agent.asking,answers});
      else{
        await post("/api/say",{session,text});
        drafts.delete(session);
        if(saying===session)$("text").value="";
      }
      notes.delete(session);
      toast("Sent to "+(to?.agent?.title||to?.label||"Claude"));
      if(selected?.session===session)show(null);
    }
  }catch(error){
    notes.set(session,error.message);
  }
  sending=false;
  renderSay();
};
const stored=key=>{try{return JSON.parse(localStorage.getItem(key))||[]}catch{return []}};
const needsYou=t=>t.panes.some(p=>stateOf(p.agent)==="waiting");
function ordered(){
  const order=stored("hiveOrder");
  const rank=t=>{const i=order.indexOf(t.id);return i<0?order.length:i};
  return [...tabs].sort((a,b)=>rank(a)-rank(b));
}
const isHidden=t=>stored("hiveHidden").includes(t.id);
const visible=()=>ordered().filter(t=>!isHidden(t)||needsYou(t)).sort((a,b)=>needsYou(b)-needsYou(a));
function setHidden(id,hide){
  const rest=stored("hiveHidden").filter(x=>x!==id);
  localStorage.setItem("hiveHidden",JSON.stringify(hide?[...rest,id]:rest));
  show(null);
  redraw();
}
function move(id,step){
  const ids=ordered().map(t=>t.id),shown=visible().map(t=>t.id);
  const other=shown[shown.indexOf(id)+step];
  if(!other)return;
  const at=ids.indexOf(id),to=ids.indexOf(other);
  [ids[at],ids[to]]=[ids[to],ids[at]];
  localStorage.setItem("hiveOrder",JSON.stringify([...ids,...stored("hiveOrder").filter(x=>!ids.includes(x))]));
  redraw();
}
let asleep=[],armed="",acting=false,actionNote="",actionFor="";
function head(text,state,word){
  put($("heading"),text);
  $("headState").className=state?"badge "+state:"";
  put($("headState"),word||"");
}
let toastTimer;
function toast(text){
  clearTimeout(toastTimer);
  put($("toast"),text);
  $("toast").hidden=false;
  toastTimer=setTimeout(()=>$("toast").hidden=true,3500);
}
const viewing=()=>JSON.stringify(selected);
function actionButton(text,body,sure){
  const id=JSON.stringify(body),b=el("button",armed===id?"armed":null,armed===id?"Tap again to "+sure:text);
  b.type="button";
  b.disabled=acting;
  b.dataset.id=id;
  b.onclick=()=>{
    if(sure&&armed!==id){
      armed=id;
      return redraw();
    }
    act(body,id);
  };
  return b;
}
async function act(body,id){
  armed="";
  actionFor=id;
  if(!key()){
    actionNote="Pair this device first: open a Claude and enter a code from hive pair.";
    return redraw();
  }
  const from=viewing();
  acting=true;
  actionNote="Working…";
  redraw();
  try{
    const done=(await post("/api/action",body,60000)).done;
    actionNote="";
    if(selected&&viewing()===from)show(null);
    toast(done);
  }catch(error){
    actionNote=error.message;
  }
  acting=false;
  redraw();
  tick();
  if(selected?.old)loadOld();
}
function actions(...buttons){
  const n=el("div","choices actions");
  n.append(...buttons);
  if(actionNote&&buttons.some(b=>b.dataset.id===actionFor))n.append(el("div","meta",actionNote));
  return n;
}
function renderAsleep(){
  const box=$("asleep");
  const sig=JSON.stringify([asleep,armed,acting,actionNote,actionFor]);
  if(box.dataset.sig===sig)return;
  box.dataset.sig=sig;
  const rows=[];
  for(const s of asleep){
    if(s.draining)rows.push(el("span",s.waiting?"warn":null,s.repo+" is wrapping up "+s.draining+(s.waiting?", "+s.waiting+" waiting on you":"")),
      actionButton("Cancel sleep "+s.repo,{action:"cancel",repo:s.repo}));
  }
  if(actionNote&&actionFor.includes('"cancel"'))rows.push(el("span",null,actionNote));
  box.replaceChildren(...rows);
  const count=asleep.reduce((n,s)=>n+s.closed.length,0);
  put($("old"),"💤 Sleeping"+(count?" "+count:""));
}
let old=null,oldError="";
async function loadOld(){
  try{
    const r=await fetch("/api/sessions",{cache:"no-store",signal:AbortSignal.timeout(60000)});
    const data=await r.json();
    if(!r.ok)throw new Error(data.error||r.statusText);
    old=data.sessions;
    oldError="";
  }catch(e){
    oldError="Could not list old sessions: "+e.message;
  }
  if(selected?.old)renderSheet();
}
function sleeperRow(title,about,body){
  const b=actionButton("",body);
  b.className="sleeper";
  b.replaceChildren(el("b",null,title),el("span",null,about),el("span","resume","Resume"));
  return b;
}
const unfolded=new Set();
function byRepo(){
  const repos=new Map();
  const group=id=>repos.get(id)||repos.set(id,{asleep:[],old:[]}).get(id);
  for(const s of asleep)for(const c of s.closed)group(s.repo).asleep.push(c);
  for(const c of old||[])group(c.repo).old.push(c);
  return repos;
}
function repoFold(id,group){
  const open=unfolded.has(id),count=group.asleep.length+group.old.length;
  const head=el("button","fold",(open?"▾ ":"▸ ")+id);
  head.type="button";
  head.append(el("span",null,[group.asleep.length&&"💤 "+group.asleep.length,count+(count===1?" session":" sessions")].filter(Boolean).join(" · ")));
  head.onclick=()=>{
    open?unfolded.delete(id):unfolded.add(id);
    renderSheet();
  };
  if(!open)return [head];
  const rows=[head,...group.asleep.map(c=>sleeperRow("💤 "+(c.title||c.name),"put to sleep · "+c.name,{action:"wake",repo:id,session:c.id}))];
  if(group.asleep.length>1)rows.push(actionButton("Resume all "+id,{action:"wake",repo:id}));
  return [...rows,...group.old.map(c=>sleeperRow(c.title,[c.where,ago(c.last)+" ago"].filter(Boolean).join(" · "),{action:"resume",session:c.id}))];
}
function oldDetail(){
  const n=el("div","sleepers");
  head("Sleeping");
  if(actionNote&&/"(wake|resume)"/.test(actionFor))n.append(el("div","meta",actionNote));
  if(oldError)n.append(el("div","meta warn",oldError));
  else if(!old)n.append(el("div","empty","Looking…"));
  for(const [id,group] of byRepo())n.append(...repoFold(id,group));
  return n;
}
$("old").onclick=()=>{
  show({old:true});
  loadOld();
};
function repoDetail(t){
  const n=el("div","choices");
  head(t.id);
  const choice=(text,act)=>{
    const b=el("button",null,text);
    b.type="button";
    b.onclick=act;
    return b;
  };
  const fresh=actions(actionButton("Fresh session",{action:"fresh",repo:t.id}));
  fresh.classList.add("primary");
  const order=el("div","choices pair");
  order.append(choice("Move up",()=>move(t.id,-1)),choice("Move down",()=>move(t.id,1)));
  const remote=actions(actionButton(t.remote?"Stop taking sessions from the Claude app":"Take new sessions from the Claude app",
    {action:"remote",repo:t.id,on:!t.remote},t.remote&&"stop"));
  if(actionNote&&actionFor.startsWith(JSON.stringify({action:"remote",repo:t.id}).slice(0,-1)+","))remote.append(el("div","meta",actionNote));
  remote.prepend(el("div","meta",t.remote?"Claude app sessions are on":"Claude app sessions are off"));
  const sleep=actions(actionButton("Sleep all of "+t.id,{action:"sleep",repo:t.id},"sleep "+t.id));
  sleep.classList.add("risky");
  n.append(fresh,order,isHidden(t)?choice("Keep showing on this phone",()=>setHidden(t.id,false)):choice("Hide on this phone",()=>setHidden(t.id,true)),remote,sleep);
  return n;
}
function renderStowed(){
  const away=tabs.filter(t=>isHidden(t)&&!needsYou(t)),box=$("stowed");
  box.hidden=!away.length;
  const sig=JSON.stringify(away.map(t=>t.id));
  if(box.dataset.sig===sig)return;
  box.dataset.sig=sig;
  box.replaceChildren(el("span",null,away.length+" hidden:"),...away.map(t=>{
    const b=el("button",null,"Show "+t.id);
    b.type="button";
    b.onclick=()=>setHidden(t.id,false);
    return b;
  }));
}

let messages=[];
const open=new Set();
function messageRow(m){
  const n=el("button","message"+(open.has(m.id)?" open":""));
  n.type="button";
  const head=el("span","head");
  if(m.key){
    const face=walker(m.key);
    face.setAttribute("class","face");
    head.append(face);
  }
  head.append(el("b",null,m.from),el("span","meta",[m.to&&"to "+m.to,m.auto&&"auto-reply",ago(m.at)+" ago"].filter(Boolean).join(" · ")));
  n.append(head,el("span","words",m.text));
  if(open.has(m.id)&&m.body)n.append(el("span","more",m.body));
  n.onclick=()=>{
    open.has(m.id)?open.delete(m.id):open.add(m.id);
    renderSheet();
  };
  return n;
}
function renderFeed(){
  head("Messages");
  const sig=JSON.stringify([messages.map(m=>[m.id,ago(m.at),m.from]),[...open],mapPick]);
  if($("detail").dataset.sig===sig)return;
  const box=$("sheet").querySelector("section"),top=box.scrollTop;
  $("detail").dataset.sig=sig;
  const shown=messages.filter(picked);
  $("detail").replaceChildren(...(messages.length?[commsMap(),...shown.map(messageRow)]:[el("div","empty","No messages yet.")]));
  box.scrollTop=top;
}
async function loadMessages(){
  try{
    const r=await fetch("/api/messages",{cache:"no-store",signal:AbortSignal.timeout(8000)});
    if(!r.ok)return;
    messages=(await r.json()).messages;
  }catch{
    return;
  }
  onMessages();
  if(selected?.feed)renderFeed();
}
$("feed").onclick=()=>show({feed:true});
function renderSheet(){
  $("sheet").hidden=!selected;
  renderSay();
  if(!selected)return;
  if(selected.feed)return renderFeed();
  if(selected.usage)return renderUsage();
  if(selected.old){
    delete $("detail").dataset.sig;
    const box=$("sheet").querySelector("section"),top=box.scrollTop;
    $("detail").replaceChildren(oldDetail());
    box.scrollTop=top;
    return;
  }
  delete $("detail").dataset.sig;
  if(selected.repo){
    const t=tabs.find(t=>t.id===selected.repo);
    if(!t)head(selected.repo);
    $("detail").replaceChildren(t?repoDetail(t):el("div","empty","Nothing open here now."));
    return;
  }
  if(selected.board){
    const t=tabs.find(t=>t.id===selected.board);
    if(!(t&&t.board))head(selected.board);
    $("detail").replaceChildren(t&&t.board?boardDetail(t):el("div","empty","Nothing open here now."));
    return;
  }
  const pane=tabs.flatMap(t=>t.panes).find(p=>p.session===selected.session);
  const sub=pane&&selected.sub&&(pane.subagents||[]).find(s=>s.id===selected.sub);
  const body=!pane||selected.sub&&!sub?el("div","empty","This one has flown the hive."):sub?subDetail(sub):paneDetail(pane);
  if(!pane||selected.sub&&!sub)head("Gone");
  else if(sub)head(sub.type);
  const box=$("sheet").querySelector("section"),top=box.scrollTop;
  $("detail").replaceChildren(body);
  box.scrollTop=top;
}
const linked=()=>location.hash.length>1?{session:decodeURIComponent(location.hash.slice(1))}:null;
addEventListener("hashchange",()=>{if(linked())show(linked())});
function show(what){
  armed=actionNote="";
  const entry=history.state?.sheet;
  if(location.hash&&!entry)history.replaceState(null,"",location.pathname);
  if(!what){
    if(entry)history.back();
  }else if(entry)history.replaceState({sheet:what},"");
  else history.pushState({sheet:what},"",location.pathname);
  selected=what;
  renderSheet();
}
addEventListener("popstate",()=>{
  armed=actionNote="";
  selected=history.state?.sheet||linked();
  renderSheet();
});
$("close").onclick=$("scrim").onclick=()=>show(null);
document.addEventListener("keydown",e=>{if(e.key==="Escape")show(null)});

let gates=[],gatesAt=0;
const asks=a=>["idle","shell"].includes(stateOf(a))&&!!a.ask;
const yesOrNo=q=>{
  const last=q.trim().split(/(?<=[.!?:])\s+/).pop();
  return /^(do|shall|should|can|may|want|would|ok|okay|happy|is it ok|go ahead)\b/i.test(last)&&!/\bor\b/i.test(last);
};
function waitingOnYou(){
  const panes=tabs.flatMap(t=>t.panes.map(p=>({p,name:t.id+" · "+(p.agent?.title||p.label)})));
  const row=({p,name},why,urgent)=>({key:p.session,name,why,urgent,act:()=>show({session:p.session})});
  return [
    ...panes.filter(x=>stateOf(x.p.agent)==="waiting").map(x=>row(x,x.p.agent.ping||x.p.agent.waitingFor||"needs you",true)),
    ...panes.filter(x=>asks(x.p.agent)).map(x=>({...row(x,x.p.agent.ask),asking:true})),
    ...gates.map(g=>({key:"gate "+g.repo+" "+g.id,name:g.repo+" · "+g.subject,why:g.kind,act:()=>{location.href="/#"+(g.kind==="plan to review"?"plan":"build")+"="+encodeURIComponent(g.repo)+"/"+encodeURIComponent(g.id)}})),
  ];
}
function renderNeeds(){
  const waiting=waitingOnYou();
  sync($("needs"),waiting,w=>w.key,()=>{
    const n=el("button");
    n.type="button";
    n.append(el("b"),el("span"));
    return n;
  },(n,w)=>{
    n.onclick=w.act;
    n.className=w.urgent?"urgent":w.asking?"asking":"";
    put(n.children[0],w.name);
    put(n.children[1],w.why);
  });
  $("needsCount").hidden=!tabs.length;
  put($("needsCount"),waiting.length?waiting.length+" waiting on you":"Nothing waiting on you");
  document.title=(waiting.length?"("+waiting.length+") ":"")+"Hive Office";
  window.HiveApp?.postMessage(JSON.stringify({waiting:waiting.length,asleep:asleep.reduce((n,s)=>n+s.closed.length,0)}));
}
async function loadGates(){
  if(Date.now()-gatesAt<30e3)return;
  gatesAt=Date.now();
  try{
    const r=await fetch("/api/gates",{cache:"no-store",signal:AbortSignal.timeout(20000)});
    if(!r.ok)return;
    gates=(await r.json()).gates;
  }catch{
    return;
  }
  renderNeeds();
}

function redraw(){
  const office=$("office");
  office.querySelector(":scope>.empty")?.remove();
  const walking=drawn&&!document.hidden&&!calm.matches,after=[];
  sync(office,visible(),t=>t.id,makeRoom,(room,t)=>after.push(updateRoom(room,t,walking)));
  if(!tabs.length)office.append(el("div","empty","No tabs open in hive."));
  after.forEach(start=>start());
  reactions.splice(0).forEach(start=>start());
  renderStowed();
  renderAsleep();
  drawn=true;
  renderSheet();
}
function render(data){
  tabs=data.tabs;
  asleep=data.asleep||[];
  if(!opened&&linked())show(linked());
  opened=true;
  renderNeeds();
  redraw();
}

let last=0,timer;
async function tick(){
  clearTimeout(timer);
  try{
    const r=await fetch("/api/live",{cache:"no-store",headers:key()?{Authorization:"Bearer "+key()}:{},signal:AbortSignal.timeout(8000)});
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
  loadMessages();
  loadGates();
  if(!document.hidden)timer=setTimeout(tick,3000);
}
document.addEventListener("visibilitychange",()=>{
  if(document.hidden)return;
  drawn=false;
  tick();
});
tick();
