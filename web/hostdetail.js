(()=>{
const strip=document.getElementById("host");
const node=(tag,text,cls)=>{const n=document.createElement(tag);if(text!=null)n.textContent=text;if(cls)n.className=cls;return n};
const gb=n=>(n/2**30).toFixed(1)+" GB";
const sheet=document.body.appendChild(node("dialog"));
sheet.id="hostSheet";

let host,detail,job,asking,problem,timer;

function button(text,act,cls){
  const b=node("button",text,cls);
  b.type="button";
  b.onclick=act;
  return b;
}
function rows(title,list){
  const box=node("section");
  box.append(node("h3",title),...list.map(([name,value])=>{
    const row=node("div",null,"row");
    row.append(node("span",name),node("b",value));
    return row;
  }));
  return box;
}
const warnings={
  docker:()=>"Permanently removes stopped containers ("+(detail?.stopped.join(", ")||"none now")+"), unused networks, untagged images and unused build cache. Volumes are kept.",
  go:()=>"Empties the Go build cache. The next builds will be slow, and a build running right now may fail."
};
const titles={docker:"Docker prune",go:"Clear Go cache"};

function action(what){
  const box=node("div",null,"action");
  if(asking!==what){
    const b=button(job?.running&&job.what===what?titles[what]+" running…":titles[what],()=>{asking=what;problem="";draw()});
    b.disabled=!!job?.running;
    box.append(b);
  }else{
    box.append(node("p",warnings[what]()),button("Yes, "+titles[what].toLowerCase(),()=>clean(what),"danger"),button("Cancel",()=>{asking=null;draw()}));
  }
  if(job?.what===what&&!job.running&&job.result)box.append(node("p",job.result,job.failed?"failed":"done"));
  return box;
}
function draw(){
  const parts=[button("Close",()=>sheet.close(),"close"),node("h2",host?.name||"This computer")];
  if(host){
    const use=u=>u?gb(u.used)+" of "+gb(u.total):"n/a";
    parts.push(rows("Now",[["CPU",host.cpu==null?"n/a":host.cpu+"%"],["Load",host.load.toFixed(1)+" on "+host.cores+" threads"],["RAM",use(host.ram)],["GPU RAM",use(host.gpu)],["Disk",use(host.disk)]]));
  }
  if(problem)parts.push(node("p",problem,"failed"));
  if(!detail){
    parts.push(node("p","Measuring Docker and the Go cache…"));
  }else{
    parts.push(
      rows("Using the most memory",detail.processes.map(p=>[p.name,gb(p.bytes)])),
      rows("Docker",detail.docker.map(d=>[d.Type,d.Size])),action("docker"),
      rows("Go",[["Build cache",gb(detail.goCache)]]),action("go"));
  }
  const top=sheet.scrollTop;
  sheet.replaceChildren(...parts);
  sheet.scrollTop=top;
}
async function get(path,wait){
  const r=await fetch(path,{cache:"no-store",signal:AbortSignal.timeout(wait)});
  if(!r.ok)throw new Error(path+": "+r.statusText);
  return r.json();
}
async function measure(){
  try{
    detail=await get("/api/host/detail",60000);
  }catch(e){
    problem=e.message;
  }
  draw();
}
async function watch(){
  clearTimeout(timer);
  if(!sheet.open)return;
  try{
    const was=job?.running;
    [host,job]=await Promise.all([get("/api/host",8000),get("/api/clean",8000)]);
    if(was&&!job.running){
      if(!job.failed){
        sheet.close();
        toast(job.result||"Done");
        return;
      }
      measure();
    }
    if(!asking)draw();
  }catch(e){
    problem=e.message;
    draw();
  }
  timer=setTimeout(watch,3000);
}
async function clean(what){
  asking=null;
  try{
    job=await post("/api/clean",{what});
  }catch(e){
    problem=key()?e.message:"Pair this device first: open a Claude, then enter the code from hive pair.";
  }
  draw();
}
function open(){
  asking=null;
  problem="";
  detail=null;
  sheet.showModal();
  history.pushState({host:true},"");
  draw();
  measure();
  watch();
}
sheet.onclose=()=>{if(history.state?.host)history.back()};
addEventListener("popstate",()=>{if(sheet.open&&!history.state?.host)sheet.close()});
strip.tabIndex=0;
strip.setAttribute("role","button");
strip.onclick=open;
strip.onkeydown=e=>{if(e.key==="Enter"||e.key===" "){e.preventDefault();open()}};
})();
