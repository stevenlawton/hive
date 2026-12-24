const SAY_FOR=5*60*1000,REPLAY_FOR=10*60*1000,BUS="Everyone";
let heard=null,mapPick=null;

const party=(key,name)=>key||name;
const ends=m=>[party(m.key,m.from),m.to?party(m.toKey,m.to):BUS];
const picked=m=>!mapPick||ends(m).includes(mapPick);
const deskOf=key=>key&&document.querySelector('.bay[data-key="'+CSS.escape(key)+'"]');
const short=(text,limit)=>text.length>limit?text.slice(0,limit-1)+"…":text;

function speak(){
  const latest=new Map();
  messages.forEach(m=>{
    if(m.key&&!latest.has(m.key)&&Date.now()-new Date(m.at)<SAY_FOR)latest.set(m.key,m);
  });
  document.querySelectorAll(".bay").forEach(bay=>{
    const m=latest.get(bay.dataset.key);
    let say=bay.querySelector(".say");
    if(!m){
      say?.remove();
      return;
    }
    if(!say){
      say=el("button","say");
      say.type="button";
      say.append(el("b"),el("span"));
      bay.append(say);
    }
    say.onclick=()=>{mapPick=m.key;show({feed:true});markRead()};
    put(say.firstChild,m.to?"To "+m.to:"To everyone");
    put(say.lastChild,m.text);
  });
}

function letter(m){
  const from=deskOf(m.key);
  if(!from||!lively())return;
  const to=deskOf(m.toKey)?.querySelector(".sprite")||from.closest(".room").querySelector(".door");
  const centre=n=>{const b=n.getBoundingClientRect();return {x:b.left+b.width/2-22,y:b.top+b.height/2-18}};
  const a=centre(from.querySelector(".sprite")),b=centre(to),w=walker(m.key);
  const bee=w.querySelector(".flyer");
  px(bee,"#fffdf5",[14,9,6,5]);
  px(bee,"#b8143a",[16,11,2,1],[15,10,1,1],[18,10,1,1]);
  w.classList.toggle("left",b.x<a.x);
  fly($("swarm"),w,flight(a,b),2600);
}

function onMessages(){
  if(!document.querySelector(".bay"))return;
  speak();
  const fresh=heard
    ?messages.filter(m=>!heard.has(m.id))
    :messages.filter(m=>Date.now()-new Date(m.at)<REPLAY_FOR).slice(0,3);
  heard=new Set(messages.map(m=>m.id));
  fresh.reverse().forEach((m,i)=>setTimeout(()=>letter(m),i*900));
}

function commsMap(){
  const names=new Map([[BUS,BUS]]),links=new Map();
  messages.forEach(m=>{
    const [from,to]=ends(m);
    names.set(from,m.from);
    if(m.to)names.set(to,m.to);
    const pair=[from,to].sort().join("\n");
    links.set(pair,(links.get(pair)||0)+1);
  });
  const others=[...names.keys()].filter(k=>k!==BUS),rows=Math.ceil(others.length/2),height=Math.max(2,rows)*40;
  const spots=new Map([[BUS,{x:180,y:height/2}]]);
  others.forEach((k,i)=>spots.set(k,{x:i<rows?128:232,y:20+(i%rows)*40}));
  const ns="http://www.w3.org/2000/svg",map=document.createElementNS(ns,"svg");
  map.setAttribute("viewBox","0 0 360 "+height);
  map.setAttribute("class","comms");
  map.setAttribute("role","group");
  map.setAttribute("aria-label","Who has been talking to whom");
  const add=(parent,tag,attrs,text)=>{
    const n=parent.appendChild(document.createElementNS(ns,tag));
    Object.entries(attrs).forEach(([k,v])=>n.setAttribute(k,v));
    if(text!=null)n.textContent=text;
    return n;
  };
  links.forEach((count,pair)=>{
    const [a,b]=pair.split("\n"),p=spots.get(a),q=spots.get(b);
    const bend=a!==BUS&&b!==BUS&&p.x===q.x?(p.x<180?p.x+44:p.x-44):(p.x+q.x)/2;
    add(map,"path",{d:"M"+p.x+" "+p.y+"Q"+bend+" "+(p.y+q.y)/2+" "+q.x+" "+q.y,class:mapPick&&a!==mapPick&&b!==mapPick?"faint":"","stroke-width":Math.min(8,1+Math.sqrt(count))});
  });
  spots.forEach((p,k)=>{
    const node=add(map,"g",{class:"node"+(k===mapPick?" chosen":"")+(k===BUS?" bus":""),tabindex:0,role:"button"});
    add(node,"polygon",{points:[[0,-13],[11,-6.5],[11,6.5],[0,13],[-11,6.5],[-11,-6.5]].map(([x,y])=>(p.x+x)+","+(p.y+y)).join(" ")});
    const side=k===BUS?0:p.x<180?-1:1;
    const name=/^a[0-9a-f]{16}$/.test(names.get(k))?"a subagent":names.get(k);
    add(node,"text",{x:p.x+side*16,y:p.y+(side?4:26),"text-anchor":side<0?"end":side?"start":"middle"},short(name,17));
    const choose=()=>{mapPick=mapPick===k?null:k;renderSheet()};
    node.onclick=choose;
    node.onkeydown=e=>{if(e.key==="Enter")choose()};
  });
  return map;
}
