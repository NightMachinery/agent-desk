import{t as e}from"./rolldown-runtime-4tVxZq34.js";import{$ as t,B as n,L as r,P as i,Q as a,R as o,St as s,U as c,W as l,_t as u,a as d,at as f,c as ee,ct as te,gt as p,h as ne,it as re,k as ie,nt as m,ot as h,q as ae,rt as g,ut as _,w as oe,x as se,z as ce}from"./refs.svelte-CQxY_4az.js";import{l as le,n as v,u as ue}from"./api-AgPr0wKK.js";var y=100,de=()=>({recent:[],counts:{},inputs:[]});function b(e,t){let n=new Map(t.recent.slice(0,7).map((e,t)=>[e,t])),r=e=>e.name?n.get(e.name)??7:8;return e.map((e,t)=>({it:e,i:t})).sort((e,n)=>{let i=r(e.it),a=r(n.it);if(i!==a)return i-a;if(i!==7)return e.i-n.i;let o=t.counts[e.it.name]??0;return(t.counts[n.it.name]??0)-o||e.it.label.length-n.it.label.length||e.it.label.localeCompare(n.it.label)}).map(e=>e.it)}var fe=e=>e.toLowerCase().split(/[^a-z0-9]+/).filter(Boolean).map(e=>e[0]).join(``);function pe(e){let t=e.toLowerCase(),n=null;try{n=new RegExp(e,`i`)}catch{}return(e,r)=>e.includes(t)||n!==null&&n.test(e)||fe(r).includes(t)}function me(e,t){let n=t.split(/\s+/).filter(Boolean).map(pe);return n.length?e.filter(e=>{let t=`${e.label} ${e.name??``} ${e.detail??``} ${e.key??``}`.toLowerCase();return n.every(n=>n(t,e.label))}).map((e,t)=>({it:e,i:t})).sort((e,t)=>e.it.label.length-t.it.label.length||e.i-t.i).map(e=>e.it):e}function he(e,t,n){let r={recent:[...e.recent],counts:{...e.counts},inputs:[...e.inputs]};t&&(r.recent=[t,...r.recent.filter(e=>e!==t)].slice(0,7),r.counts[t]=(r.counts[t]??0)+1);let i=n.trim();return i&&(r.inputs=[i,...r.inputs.filter(e=>e!==i)].slice(0,y)),r}function ge(e,t,n,r){let i=Math.max(-1,Math.min(e.length-1,t+n));return{at:i,text:i<0?r:e[i]}}var _e=`agent-desk.mx`;function ve(e=globalThis.localStorage){try{let t=JSON.parse(e?.getItem(_e)??`null`);if(t&&Array.isArray(t.recent)&&Array.isArray(t.inputs)&&t.counts&&typeof t.counts==`object`)return t}catch{}return de()}function ye(e,t=globalThis.localStorage){try{t?.setItem(_e,JSON.stringify(e))}catch{}}function be(e){let t=e.replace(/\\ /g,`\0`).split(/\s+/).filter(Boolean),n=[],r=[],i=!1,a=!1;for(let e of t){let t=e.replace(/\0/g,` `),o=t.toLowerCase(),s=t!==o;if(s||(t=o),r.length&&!a&&t===`|`){i=!1,a=!0;continue}a=!1;let c=`exact`,l=!1;t.startsWith(`!`)&&(l=!0,t=t.slice(1)),t!==`$`&&t.endsWith(`$`)&&(c=`suffix`,t=t.slice(0,-1)),t.startsWith(`'`)?(c=`fuzzy`,t=t.slice(1)):t.startsWith(`^`)&&(c=c===`suffix`?`equal`:`prefix`,t=t.slice(1)),t&&(i&&(n.push(r),r=[]),r.push({type:c,inverse:l,text:t,caseSensitive:s}),i=!0)}return r.length&&n.push(r),n}function xe(e,t){let n=0;for(let r of e)if(r===t[n]&&++n===t.length)return!0;return!1}function Se(e,t){let n=e.caseSensitive?t:t.toLowerCase(),r=e.text,i=/^\s/.test(r)?n:n.trimStart(),a=/\s$/.test(r)?n:n.trimEnd();switch(e.type){case`prefix`:return i.startsWith(r);case`suffix`:return a.endsWith(r);case`equal`:return n.trim()===r.trim();case`fuzzy`:return xe(n,r);default:return n.includes(r)}}var Ce=(e,t)=>e.every(e=>e.some(e=>Se(e,t)!==e.inverse));function we(e,t,n=e=>e.label){let r=be(t);return r.length?e.filter(e=>Ce(r,String(n(e)??``))):e}var Te=e((e=>{Object.defineProperty(e,"__esModule",{value:!0}),e.parseEDNString=e.EDNListParser=void 0;var t;(function(e){e[e.idle=0]=`idle`,e[e.string=1]=`string`,e[e.escape=2]=`escape`,e[e.unicode=3]=`unicode`,e[e.comment=4]=`comment`})(t||={});var n;(function(e){e[e.vector=0]=`vector`,e[e.list=1]=`list`,e[e.map=2]=`map`,e[e.set=3]=`set`,e[e.tag=4]=`tag`})(n||={});var r={t:`	`,r:`\r`,n:`
`,b:`\b`,f:`\f`,"\\":`\\`,'"':`"`},i=[`,`,` `,`	`,`
`,`\r`],a=/^[0-9a-fA-F]$/,o=/^\\u[0-9a-fA-F]{4}$/,s=/^[-+]?(0|[1-9][0-9]*)$/,c=/^[-+]?(0|[1-9][0-9]*)N$/,l=/^[-+]?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?(0|[1-9][0-9]*))?M?$/,u={inst:e=>{if(typeof e!=`string`)throw Error(`#inst value must be a string`);return new Date(e)}},d=class{constructor({mapAs:e=`doubleArray`,setAs:n=`object`,keywordAs:r=`object`,symbolAs:i=`object`,charAs:a=`object`,listAs:o=`object`,tagHandlers:s={},objectKeysAs:c}={}){this.stack=[],this.mode=t.idle,this.state=``,this.started=!1,this.done=!1,this.mapAs=e,this.setAs=n,this.keywordAs=r,this.symbolAs=i,this.charAs=a,this.listAs=o,this.objectKeysAs=c,this.tagHandlers={...u,...s}}updateStack(){if(this.stack.length===0||this.result===void 0)return;let[e,t]=this.stack[this.stack.length-1];if(e===n.vector)t.push(this.result);else if(e===n.list)t.push(this.result);else if(e===n.set)t.push(this.result);else if(e===n.map)t[1].length>0?t[0].push([t[1].pop(),this.result]):t[1].push(this.result);else if(e===n.tag){if(this.stack.pop(),t===`_`)this.result=void 0;else{let e=this.tagHandlers[t];this.result=e?e(this.result):{tag:t,val:this.result}}this.updateStack();return}this.result=void 0}match(){if(this.state===`nil`)this.result=null;else if(this.state===`true`)this.result=!0;else if(this.state===`false`)this.result=!1;else if(this.state[0]===`:`)this.result=this.keywordAs===`string`?this.state.substr(1):{key:this.state.substr(1)};else if(this.state[0]===`#`)this.stack.push([n.tag,this.state.substr(1)]),this.result=void 0;else if(s.test(this.state))this.result=parseInt(this.state,10);else if(l.test(this.state))this.result=parseFloat(this.state);else if(c.test(this.state))this.result=BigInt(this.state.substr(0,this.state.length-1));else if(this.state[0]===`\\`){let e;e=this.state===`\\space`?` `:this.state===`\\newline`?`
`:this.state===`\\return`?`\r`:this.state===`\\tab`?`	`:this.state===`\\\\`?`\\`:o.test(this.state)?String.fromCharCode(parseInt(this.state.slice(2),16)):this.state.substr(1),this.result=this.charAs===`string`?e:{char:e}}else this.state!==``&&(this.result=this.symbolAs===`string`?this.state:{sym:this.state});this.state=``}next(e){let o=[];for(let s=0;s<e.length;s++){this.stack.length===0&&this.result!==void 0&&(o.push(this.result),this.result=void 0);let c=e[s];if(this.mode===t.idle){if(c===`"`){this.match(),this.updateStack(),this.mode=t.string,this.state=``;continue}if(c===`;`){this.mode=t.comment;continue}if(i.includes(c)){this.match(),this.updateStack();continue}if(c===`}`){if(this.match(),this.updateStack(),this.stack.length!==0){let[e,t]=this.stack.pop();if(e===n.map){if(t[1].length>0)throw Error(`Map literal must contain an even number of forms`);this.result=this.mapAs===`object`?t[0].reduce((e,[t,n])=>{let r=t,i=n;return typeof t==`object`&&this.objectKeysAs&&(r=JSON.stringify(t),this.objectKeysAs===`object`&&(i={key:t,value:i})),{...e,[r]:i}},{}):this.mapAs===`map`?new Map(t[0]):{map:t[0]}}else this.result=this.setAs===`array`?t:this.setAs===`set`?new Set(t):{set:t}}this.updateStack();continue}if(c===`]`){this.match(),this.updateStack();let[,e]=this.stack.pop();this.result=e,this.updateStack();continue}if(c===`)`){if(this.match(),this.updateStack(),this.stack.length===0)return this.result!==void 0&&o.push(this.result),this.done=!0,o;let[,e]=this.stack.pop();this.result=this.listAs===`array`?e:{list:e},this.updateStack();continue}if(c===`[`){this.match(),this.updateStack(),this.stack.push([n.vector,[]]);continue}if(c===`(`){if(!this.started){this.started=!0;continue}this.match(),this.updateStack(),this.stack.push([n.list,[]]);continue}let e=this.state+c;if(e===`#_`){this.stack.push([n.tag,c]),this.result=void 0,this.state=``;continue}if(e.endsWith(`#{`)){this.state=this.state.slice(0,-1),this.match(),this.updateStack(),this.stack.push([n.set,[]]),this.state=``;continue}if(c===`{`){this.match(),this.updateStack(),this.stack.push([n.map,[[],[]]]),this.state=``;continue}this.state+=c}else if(this.mode===t.string){if(c===`\\`){this.stack.push([this.mode,this.state]),this.mode=t.escape,this.state=``;continue}if(c===`"`){this.mode=t.idle,this.result=this.state,this.updateStack(),this.state=``;continue}this.state+=c}else if(this.mode===t.escape){if(c===`u`){this.mode=t.unicode,this.state=``;continue}let e=r[c];if(e===void 0)throw Error(`Unexpected escape character: \\${c}`);let[n,i]=this.stack.pop();this.mode=n,this.state=i+e}else if(this.mode===t.unicode){if(!a.test(c))throw Error(`Invalid unicode escape: \\u${this.state}${c}`);if(this.state+=c,this.state.length===4){let e=parseInt(this.state,16),[t,n]=this.stack.pop();this.mode=t,this.state=n+String.fromCharCode(e)}}else this.mode===t.comment&&c===`
`&&(this.mode=t.idle)}return o}isDone(){return this.done}};e.EDNListParser=d,e.parseEDNString=(e,t)=>{let n=new d(t),[r]=n.next(`(`+e+`
)`);if(!n.isDone())throw Error(`Unexpected end of EDN input`);return r===void 0?null:r}})),Ee=e((e=>{Object.defineProperty(e,"__esModule",{value:!0}),e.validateTagName=e.validateKeywordName=e.validateSymbolName=void 0;var t=/[a-zA-Z0-9.*+!_?$%&<>=-]/,n=new Set([`inst`,`uuid`]),r=(e,n)=>{for(let r=0;r<e.length;r++){let i=e[r];if(r===0&&(i===`:`||i===`#`))throw Error(`Invalid character '${i}' at start of name component`);if(!t.test(i)&&!(n&&r>0&&(i===`:`||i===`#`)))throw Error(`Invalid character '${i}' in name`)}};e.validateSymbolName=e=>{if(e===`/`)return;if(e.length===0)throw Error(`Symbol name cannot be empty`);let t=e[0];if(/[0-9]/.test(t)||(t===`-`||t===`+`||t===`.`)&&e.length>1&&/[0-9]/.test(e[1]))throw Error(`Invalid symbol: ${e}`);let n=e.split(`/`);if(n.length>2)throw Error(`Invalid symbol: ${e}`);if(n.length===2){let[t,i]=n;if(t===``||i===``)throw Error(`Invalid symbol: ${e}`);r(t,!1),r(i,!1)}else r(e,!0)},e.validateKeywordName=t=>{if(t.startsWith(`/`)||t.startsWith(`:`)||t===`/`)throw Error(`Invalid keyword: :${t}`);(0,e.validateSymbolName)(t)},e.validateTagName=t=>{if(!/^[a-zA-Z]/.test(t))throw Error(`Invalid tag: #${t}`);if((0,e.validateSymbolName)(t),!n.has(t)&&!t.includes(`/`))throw Error(`Invalid tag: #${t} (user tags must contain a prefix)`)}})),De=e((e=>{Object.defineProperty(e,"__esModule",{value:!0}),e.toEDNStringFromSimpleObject=e.toEDNString=e.toSymbol=e.toKeyword=e.tagValue=void 0;var t=Ee(),n=e=>e.key!==void 0,r=e=>e.sym!==void 0,i=e=>e.map!==void 0,a=e=>e.set!==void 0,o=e=>e.list!==void 0,s=e=>e.tag!==void 0,c=e=>e.char!==void 0,l=new Map([[` `,`space`],[`
`,`newline`],[`	`,`tab`],[`\r`,`return`]]),u=e=>{if(!Number.isFinite(e))throw TypeError(`Cannot represent ${e} in EDN`);return e.toString()};e.tagValue=(e,n)=>((0,t.validateTagName)(e),{tag:e,val:n}),e.toKeyword=e=>((0,t.validateKeywordName)(e),{key:e}),e.toSymbol=e=>((0,t.validateSymbolName)(e),{sym:e}),e.toEDNString=d=>{if(typeof d==`string`)return JSON.stringify(d);if(Array.isArray(d))return`[${d.map(e.toEDNString).join(` `)}]`;if(typeof d==`number`)return u(d);if(typeof d==`boolean`)return JSON.stringify(d);if(d===null)return`nil`;if(d instanceof Date)return`#inst "${d.toISOString()}"`;if(typeof d==`bigint`)return`${d}N`;if(d instanceof Map)return`{${[...d].map(([t,n])=>`${(0,e.toEDNString)(t)} ${(0,e.toEDNString)(n)}`).join(` `)}}`;if(d instanceof Set)return`#{${[...d].map(e.toEDNString).join(` `)}}`;if(i(d))return`{${d.map.map(([t,n])=>`${(0,e.toEDNString)(t)} ${(0,e.toEDNString)(n)}`).join(` `)}}`;if(a(d))return`#{${d.set.map(e.toEDNString).join(` `)}}`;if(n(d))return(0,t.validateKeywordName)(d.key),`:${d.key}`;if(r(d))return(0,t.validateSymbolName)(d.sym),d.sym;if(o(d))return`(${d.list.map(e.toEDNString).join(` `)})`;if(s(d))return(0,t.validateTagName)(d.tag),`#${d.tag} ${(0,e.toEDNString)(d.val)}`;if(c(d))return`\\${l.get(d.char)||d.char}`;throw TypeError(`Unknown type: ${JSON.stringify(d)}`)},e.toEDNStringFromSimpleObject=(n,r={keysAs:`keyword`})=>{if(typeof n==`string`)return JSON.stringify(n);if(Array.isArray(n))return`[${n.map(t=>(0,e.toEDNStringFromSimpleObject)(t,r)).join(` `)}]`;if(typeof n==`number`)return u(n);if(typeof n==`boolean`)return JSON.stringify(n);if(n===null)return`nil`;if(n instanceof Date)return`#inst "${n.toISOString()}"`;if(typeof n==`bigint`)return`${n}N`;if(n instanceof Map)return`{${[...n].map(([t,n])=>`${(0,e.toEDNStringFromSimpleObject)(t,r)} ${(0,e.toEDNStringFromSimpleObject)(n,r)}`).join(` `)}}`;if(n instanceof Set)return`#{${[...n].map(t=>(0,e.toEDNStringFromSimpleObject)(t,r)).join(` `)}}`;if(typeof n==`object`)return`{${Object.entries(n).map(([n,i])=>(r.keysAs!==`string`&&(0,t.validateKeywordName)(n),`${r.keysAs===`string`?JSON.stringify(n):`:${n}`} ${(0,e.toEDNStringFromSimpleObject)(i,r)}`)).join(` `)}}`;throw TypeError(`Unknown type: ${JSON.stringify(n)}`)}})),Oe=e((e=>{Object.defineProperty(e,"__esModule",{value:!0}),e.toSymbol=e.toKeyword=e.tagValue=e.toEDNStringFromSimpleObject=e.toEDNString=e.parseEDNString=void 0;var t=Te();Object.defineProperty(e,"parseEDNString",{enumerable:!0,get:function(){return t.parseEDNString}});var n=De();Object.defineProperty(e,"toEDNString",{enumerable:!0,get:function(){return n.toEDNString}}),Object.defineProperty(e,"toEDNStringFromSimpleObject",{enumerable:!0,get:function(){return n.toEDNStringFromSimpleObject}}),Object.defineProperty(e,"tagValue",{enumerable:!0,get:function(){return n.tagValue}}),Object.defineProperty(e,"toKeyword",{enumerable:!0,get:function(){return n.toKeyword}}),Object.defineProperty(e,"toSymbol",{enumerable:!0,get:function(){return n.toSymbol}})}))(),x=[`list`,`detail`,`side`],S=[`normal`,...x,`dialog`,`insert`],C=[`task`,`deliverable`,`screen`,`secret`,`message`,`quota`,`settings`,`verbatim`,`spend`],ke=65536,Ae=4,w=class extends Error{constructor(e,t=``){super(t?`${t}: ${e}`:e),this.reason=e,this.entry=t}},je=new Map(Object.entries({spc:`SPC`,ret:`RET`,esc:`ESC`,tab:`TAB`,del:`DEL`,backspace:`DEL`,"<delete>":`<delete>`,delete:`<delete>`,"<up>":`<up>`,up:`<up>`,"<down>":`<down>`,down:`<down>`,"<left>":`<left>`,left:`<left>`,"<right>":`<right>`,right:`<right>`,"<home>":`<home>`,home:`<home>`,"<end>":`<end>`,end:`<end>`,"<prior>":`<prior>`,pgup:`<prior>`,"<next>":`<next>`,pgdown:`<next>`})),Me=/^<?f([1-9]|[12][0-9]|3[0-5])>?$/i,Ne={C:`c`,M:`m`,S:`s`,s:`super`,ctrl:`c`,alt:`m`,shift:`s`,super:`super`};function Pe(e){let t={c:!1,m:!1,s:!1,super:!1},n=e;for(;;){let r=/^([CMSs])-(.+)$/.exec(n)??/^(ctrl|alt|shift|super)\+(.+)$/i.exec(n);if(!r)break;let i=Ne[r[1].length>1?r[1].toLowerCase():r[1]];if(t[i])throw new w(`"${e}" names a modifier twice`);t[i]=!0,n=r[2]}let r=je.get(n.toLowerCase()),i=!r&&n.length>1&&Me.exec(n);i&&(r=`<f${i[1]}>`);let a=!!r;if(!r){if([...n].length!==1)throw new w(`"${e}": unknown key "${n}"`);if(r=n,/^[A-Z]$/.test(r)&&(t.s=!0,r=r.toLowerCase()),t.s){if(!/^[a-z]$/.test(r))throw new w(`"${e}": write the character Shift types, not S-`);r=r.toUpperCase()}}if(a&&t.s&&r===`SPC`)throw new w(`"${e}": Shift with Space types a space`);return(t.c?`C-`:``)+(t.m?`M-`:``)+(t.super?`s-`:``)+(a&&t.s?`S-`:``)+r}function Fe(e){if(typeof e!=`string`||e===``)throw new w(`a chord must be a non-empty string`);let t=e.split(` `);if(t.some(e=>e===``))throw new w(`"${e}": separate strokes with single spaces`);if(t.length>Ae)throw new w(`"${e}": more than ${Ae} strokes`);return t.map(Pe)}var Ie={mapAs:`doubleArray`,keywordAs:`object`,listAs:`array`,setAs:`array`,tagHandlers:{inst:e=>({tag:`inst`,val:e}),uuid:e=>({tag:`uuid`,val:e})}},Le=`agent-desk/end`,T=e=>!!e&&typeof e==`object`&&typeof e.key==`string`&&Object.keys(e).length===1,Re=e=>!!e&&typeof e==`object`&&Array.isArray(e.map),E=e=>T(e)?`:${e.key}`:typeof e==`string`?JSON.stringify(e):e===null?`nil`:JSON.stringify(e);function ze(e){if(typeof e!=`string`)throw new w(`no text`);if(new TextEncoder().encode(e).length>65536)throw new w(`the file is larger than ${ke/1024} KiB`);let t;try{t=(0,Oe.parseEDNString)(`[${e}\n:${Le}]`,Ie)}catch(e){throw new w(`not valid EDN: ${e instanceof TypeError?`a closing bracket without its opening one`:e?.message??String(e)}`)}if(!Array.isArray(t)||!T(t.at(-1))||t.at(-1).key!==Le)throw new w(`not valid EDN: a closing bracket without its opening one, or a #_ with nothing after it`);if(t=t.slice(0,-1),t.length===0)throw new w(`the file is empty: write {} for no changes`);if(t.length>1||!Re(t[0]))throw new w(`the file must hold exactly one map, {...}`);let n={maps:new Map},r=new Set;for(let[e,i]of t[0].map){if(!T(e))throw new w(`${E(e)} is not a keyword: name a map like :normal`);let t=e.key,a=`:${t}`;if(r.has(t))throw new w(`appears twice`,a);if(r.add(t),t===`localleader`){if(!Array.isArray(i))throw new w(`must be a vector of chords, like ["," "SPC m"]`,a);n.localleader=i.map(e=>{try{return Fe(e).join(` `)}catch(e){throw new w(e.reason??String(e),a)}})}else if(t===`keyless`){if(!Array.isArray(i)||!i.every(T))throw new w(`must be a vector of command keywords`,a);n.keyless=i.map(e=>e.key)}else if(S.includes(t)||C.includes(t)){if(!Re(i))throw new w(`must be a map from chords to commands`,a);n.maps.set(t,Be(i,a))}else throw new w(`unknown map (known: ${[...S,...C,`localleader`,`keyless`].map(e=>`:`+e).join(` `)})`,a)}return n}function Be(e,t){let n=[],r=new Map,i=new Map;for(let[a,o]of e.map){let e=`${t} ${E(a)}`;if(typeof a!=`string`)throw new w(`a chord must be a string, like "g c"`,e);if(r.has(a))throw new w(`appears twice`,e);r.set(a,!0);let s;try{s=Fe(a).join(` `)}catch(t){throw new w(t.reason??String(t),e)}if(i.has(s))throw new w(`the same chord as ${JSON.stringify(i.get(s))}`,e);i.set(s,a);let c;if(o===null)c=null;else if(T(o)){if(o.key.includes(`/`))throw new w(`${E(o)}: write the command without a namespace`,e);c={cmd:o.key}}else if(typeof o==`string`){if(!o.trim())throw new w(`an empty label`,e);c={label:o}}else throw new w(`${E(o)}: a binding is a command keyword, nil, or a label string`,e);n.push({chord:s,raw:a,value:c})}return n}var Ve=0,D=(e,t)=>t.length<e.length&&t.every((t,n)=>e[n]===t),O=e=>e.split(` `),k=(e,t)=>`:${e} ${JSON.stringify(t)}`;function He(e,t,n){let r={maps:new Map,localleader:[],keyless:new Set,version:++Ve};for(let e of[...S,...C])r.maps.set(e,{binds:new Map,labels:new Map});return Ue(r,e,n,!1),t&&Ue(r,t,n,!0),Ge(r,n,!!t),r}function Ue(e,t,n,r){t.localleader&&(e.localleader=t.localleader);for(let r of t.keyless??[]){if(!n.has(r))throw new w(`no command :${r}`,`:keyless`);e.keyless.add(r)}for(let[i,a]of t.maps){let t=e.maps.get(i);for(let{chord:e,raw:o,value:s}of a){let a=`:${i} ${JSON.stringify(o)}`;if(r&&We(i,e,s,a),s===null)t.binds.delete(e),t.labels.delete(e);else if(`cmd`in s){let r=n.get(s.cmd);if(!r)throw new w(`no command :${s.cmd}; SPC h f lists the commands`,a);if(x.includes(i)&&r.pane&&r.pane!==i)throw new w(`:${s.cmd} works only in the ${r.pane} pane`,a);if(C.includes(i)&&r.pane&&r.pane!==`dialog`)throw new w(`:${s.cmd} works only in the ${r.pane} pane, so not after the localleader`,a);if(i===`dialog`&&r.pane!==`dialog`&&!r.anywhere)throw new w(`:${s.cmd} does not work in a sheet`,a);if(i!==`dialog`&&r.pane===`dialog`)throw new w(`:${s.cmd} works only in a sheet (:dialog)`,a);t.labels.delete(e),t.binds.set(e,s.cmd)}else t.labels.set(e,s.label)}}}function We(e,t,n,r){let i=O(t),a=i[0];if(i.some(e=>/(^|-)s-/.test(e)))throw new w(`Command (s-) keys belong to the browser`,r);if(a===`ESC`||a===`C-g`)throw new w(`${a} always backs out; it cannot be rebound`,r);if(e===`insert`){if(a===`C-[`)throw new w(`C-[ always leaves the text box`,r);if(n&&`cmd`in n&&!/^(C-|M-)/.test(a))throw new w(`in a text box a chord must start with C- or M-, or it would type`,r)}else if(!C.includes(e)&&/^[1-9]$/.test(a))throw new w(`digits start a count`,r)}function Ge(e,t,n){for(let[t,n]of e.maps){let r=[...n.binds.keys()].map(O);for(let e of r)for(let n of r)if(D(n,e))throw new w(`runs a command and also starts ${JSON.stringify(n.join(` `))}`,k(t,e.join(` `)));for(let[r,i]of n.labels){if(n.binds.has(r))throw new w(`a label (${JSON.stringify(i)}) on a chord that runs a command`,k(t,r));let a=O(r);if(!(x.includes(t)?[n,e.maps.get(`normal`)]:[n]).some(e=>[...e.binds.keys()].some(e=>D(O(e),a))))throw new w(`a label (${JSON.stringify(i)}) on a chord that starts nothing`,k(t,r))}if(t===`insert`){for(let e of n.binds.keys())if(!/^(C-|M-|s-)/.test(O(e)[0]))throw new w(`in a text box a chord must start with C- or M-`,k(t,e))}}if(![...e.maps.get(`normal`).binds.values()].includes(`m-x`))throw new w(n?`the last key for :m-x in :normal was removed; commands need a way in`:`no key for :m-x in :normal`)}function Ke(e){let t=[];for(let[n,r]of e.maps){let i=C.includes(n);for(let[a,o]of r.binds)if(!i)t.push({keys:a,seq:O(a),cmd:o,map:n});else for(let r of e.localleader)t.push({keys:`${r} ${a}`,seq:O(`${r} ${a}`),cmd:o,map:n})}return t}function qe(e,{insert:t=!1,dialog:n=!1,pane:r=`list`,context:i=``}={}){if(t)return[`insert`];if(n)return[`dialog`];let a=[];return i&&e.maps.get(i)?.binds.size&&e.localleader.length&&a.push(i),a.push(r,`normal`),a}function Je(e,t){let n=qe(e,t),r=Ke(e),i=[];for(let e of n)for(let t of r)t.map===e&&(i.some(n=>n.map!==e&&(n.keys===t.keys||D(t.seq,n.seq)||D(n.seq,t.seq)))||i.push(t));let a=new Map;for(let t of n){let n=e.maps.get(t);if(C.includes(t))for(let r of e.localleader){a.has(r)||a.set(r,t);for(let[e,t]of n.labels)a.has(`${r} ${e}`)||a.set(`${r} ${e}`,t)}else for(let[e,t]of n.labels)a.has(e)||a.set(e,t)}return{maps:n,binds:i,labels:a}}function A(e,t){let n=t.join(` `);return{hit:e.binds.find(e=>e.keys===n)??null,more:e.binds.some(e=>D(e.seq,t))}}function Ye(e,t,n=Ke(e)){let r=[`normal`,...x,...C,`dialog`,`insert`],i=n.filter(e=>e.cmd===t);return i.sort((e,t)=>e.seq.length-t.seq.length||r.indexOf(e.map)-r.indexOf(t.map)),i[0]?.keys??``}var Xe=`; agent-desk's built-in keymap, in the evilify skill's shared EDN format
; (evilify/keymap-edn.md). keys.edn next to config.toml on the desk machine
; (normally ~/.config/agent-desk/keys.edn) overlays it: an entry there
; replaces the one here with the same chord, and nil removes it.
; docs/keyboard.md describes the maps, their order and the extensions;
; docs/spec-keymap.md the rules these keys follow.
;
; The commands are defined in keymap.js. A string labels a prefix in the
; key guide. Keys in a pane's map work only while that pane has focus, and
; hide :normal's keys with the same chord.
;
; The scheme, in short: every command has a home in a group (a leader group,
; a vim prefix, or the localleader), and frequent ones a short key too; a
; leader entry reuses its short key's letter (p pins, so SPC b p pins);
; Shift reverses or widens; short keys never do what cannot be undone.
{:normal
 {"SPC"     "leader"
  "SPC b"   "item"
  "SPC d"   "node"
  "SPC h"   "help"
  "SPC i"   "message box"
  "SPC n"   "new"
  "SPC o"   "open"
  "SPC q"   "session"
  "SPC s"   "search"
  "SPC t"   "toggle"
  "SPC w"   "window"
  "SPC x"   "select"
  "g"       "go"
  "y"       "yank"
  "C-w"     "window"

  ; Help and pickers.
  "?"       :cheatsheet
  "SPC ?"   :bindings
  "SPC h b" :bindings
  "SPC h k" :describe-key
  "SPC h f" :describe-command
  ":"       :m-x
  "M-x"     :m-x
  "SPC :"   :m-x
  "SPC SPC" :find
  "SPC ,"   :switch-item
  "SPC RET" :go-node
  "f"       :hints
  "SPC j"   :hints
  "/"       :search
  "SPC s s" :search
  "SPC s c" :search-clear
  "ESC"     :escape
  "C-g"     :escape

  ; Moving.
  "n"       :next-open
  "N"       :prev-open
  "J"       :next-item
  "K"       :prev-item
  "C-j"     :next-item
  "C-k"     :prev-item
  "-"       :up

  ; g: go somewhere.
  "g h"     :top
  "g s"     :settings
  "g S"     :settings-global
  "g v"     :verbatim
  "g V"     :verbatim-all
  "g c"     :tasks
  "g C"     :tasks-all
  "g m"     :sync
  "g u"     :spend
  "g k"     :secrets
  "g b"     :bin
  "g a"     :recordings
  "g r"     :refresh
  "g R"     :reload-page
  "g o"     :open-node
  "g w"     :session
  "g t"     :thread-root
  "g n"     :open-replacement
  "g i"     :focus-item
  "g q"     :choices-back

  ; SPC b: the open item (or the selection). Short keys first.
  "a"       :answer
  "t"       :take
  "r"       :message
  "R"       :reply-entry
  "O"       :open-entry
  "D"       :dismiss-entry
  "i"       :insert
  "d"       :read
  "U"       :unread
  "u"       :undo
  "p"       :pin
  "x"       :select
  "SPC b a" :answer
  "SPC b t" :take
  "SPC b r" :message
  "SPC b R" :reply-entry
  "SPC b O" :open-entry
  "SPC b D" :dismiss-entry
  "SPC b c" :frozen-copy
  "SPC b f" :fold-entry
  "SPC b F" :fold-entries
  "SPC b U" :unfold-entries
  "SPC b d" :read
  "SPC b u" :unread
  "SPC b p" :pin
  "SPC b z" :defer
  "SPC b x" :select
  "SPC b n" :next-open
  "SPC b N" :prev-open
  "SPC b b" :switch-item
  "SPC b o" :open-node
  "SPC b w" :session
  "SPC b e" :org-export-item

  ; SPC i: the message box.
  "SPC i i" :insert
  "SPC i f" :attach
  "SPC i v" :voice-toggle
  "M-'"     :voice-toggle
  "SPC i r" :voice-recordings
  "SPC i n" :notify-menu
  "SPC i s" :send-menu
  "SPC i x" :draft-discard
  "SPC i c" :reply-to-cancel
  "SPC i a" :task-at
  "M-a"     :task-at

  ; SPC n: new.
  "c"       :task-add
  "SPC n t" :task-add
  "SPC n m" :node-message
  "SPC n v" :node-velocity

  ; SPC d: the node shown.
  "SPC d f" :go-node
  "SPC d u" :up
  "SPC d h" :top
  "SPC d d" :node-read-all
  "SPC d s" :node-settings
  "SPC d a" :agent-archive
  "SPC d D" :node-delete
  "SPC d e" :org-export-node
  "SPC d i" :org-export-inbox

  ; SPC o: open a page.
  "SPC o s" :settings
  "SPC o S" :settings-global
  "SPC o v" :verbatim
  "SPC o V" :verbatim-all
  "SPC o t" :tasks
  "SPC o T" :tasks-all
  "SPC o m" :sync
  "SPC o u" :spend
  "SPC o c" :codex-accounts
  "SPC o q" :quota-reserve
  "SPC o k" :secrets
  "SPC o b" :bin
  "SPC o r" :recordings
  "SPC o o" :section-order
  "SPC o n" :nav-criteria
  "SPC o a" :reminders
  "SPC o f" :edit-sets

  ; SPC q: the session.
  "SPC q r" :reload-page
  "SPC q s" :screen-release

  ; SPC t: toggles.
  "SPC t a" :toggle-all
  "SPC t h" :toggle-hour
  "SPC t o" :toggle-old
  "SPC t r" :toggle-read-sort
  "SPC t d" :deliverables-show
  "SPC t t" :tasks-show
  "SPC t n" :finished-show
  "SPC t s" :toggle-select
  "SPC t c" :toggle-auto-continue
  "SPC t C" :auto-continue-default
  "SPC t b" :toggle-sidebar
  "SPC t l" :toggle-list
  "SPC t f" :pane-fullscreen

  ; SPC w and C-w: panes.
  "SPC w h" :pane-left
  "SPC w l" :pane-right
  "SPC w w" :pane-next
  "SPC w s" :pane-side
  "SPC w d" :pane-detail
  "SPC w 1" :pane-side
  "SPC w 2" :pane-list
  "SPC w 3" :pane-detail
  "SPC w o" :pane-fullscreen
  "SPC w c" :pane-hide
  "SPC w =" :panes-reset
  "SPC w <" :pane-narrower
  "SPC w >" :pane-wider
  "C-w h"   :pane-left
  "C-w l"   :pane-right
  "C-w w"   :pane-next
  "C-w o"   :pane-fullscreen
  "C-w c"   :pane-hide
  "C-w ="   :panes-reset
  "C-w <"   :pane-narrower
  "C-w >"   :pane-wider
  "M-1"     :pane-side
  "M-2"     :pane-list
  "M-3"     :pane-detail

  ; y: everything copyable.
  "y y"     :yank-link
  "y i"     :yank-id
  "y r"     :yank-resume
  "y a"     :yank-paseo
  "y p"     :yank-path
  "y f"     :yank-hint
  "y m"     :yank-markdown
  "y q"     :quota-copy-ids
  "y l"     :push-logs
  "y b"     :push-brave-setting

  ; SPC x: selecting.
  "V"       :visual
  "v"       :visual
  "SPC x a" :select-all
  "SPC x c" :select-clear
  "SPC x d" :list-read-all}

 :list
 {"z"       "fold"
  "j"       :next-item
  "k"       :prev-item
  "<down>"  :next-item
  "<up>"    :prev-item
  "g g"     :first-item
  "G"       :last-item
  "}"       :next-section
  "{"       :prev-section
  "z a"     :fold
  "z c"     :fold-close
  "z o"     :fold-open
  "z M"     :fold-all
  "z R"     :unfold-all
  "z d"     :deferred-fold
  "z g"     :fold-group
  "C-d"     :list-half-down
  "C-u"     :list-half-up
  "RET"     :read-in-detail
  "l"       :read-in-detail
  "o"       :read-in-detail
  "h"       :pane-side}

 :detail
 {"z"       "fold"
  "j"       :scroll-down
  "k"       :scroll-up
  "<down>"  :scroll-down
  "<up>"    :scroll-up
  "C-d"     :half-down
  "C-u"     :half-up
  "C-f"     :page-down
  "C-b"     :page-up
  "g g"     :scroll-top
  "G"       :scroll-bottom
  "z a"     :fold-entry
  "z M"     :fold-entries
  "z R"     :unfold-entries
  "h"       :back-to-list
  "q"       :close}

 :side
 {"j"       :side-next
  "k"       :side-prev
  "<down>"  :side-next
  "<up>"    :side-prev
  "g g"     :side-first
  "G"       :side-last
  "l"       :side-open
  "o"       :side-open
  "RET"     :side-open}

 ; While a sheet or the image viewer is open, only these keys work.
 :dialog
 {"j"       :sheet-next
  "k"       :sheet-prev
  "C-n"     :sheet-next
  "C-p"     :sheet-prev
  "<down>"  :sheet-next
  "<up>"    :sheet-prev
  "g g"     :sheet-first
  "G"       :sheet-last
  "C-g"     :sheet-close
  "q"       :sheet-close
  "h"       :image-prev
  "l"       :image-next
  "<left>"  :image-prev
  "<right>" :image-next
  "?"       :cheatsheet
  ":"       :m-x
  "M-x"     :m-x
  "f"       :hints}

 ; Inside a text box. ESC, C-g and C-[ always leave it.
 :insert
 {"M-x"     :m-x
  "M-'"     :voice-toggle
  "M-a"     :task-at
  "M-DEL"   :kill-word-backward}

 ; The context maps hold the keys typed after the localleader (, or SPC m):
 ; what only the open thing has. The same letter means the same idea across
 ; them: o opens, r retries or replaces, y and n say yes and no.
 :localleader ["," "SPC m"]

 :task
 {"s"       :task-status
  "o"       :task-reopen
  "d"       :task-done
  "D"       :task-drop
  "x"       :task-drop-why
  "z"       :task-defer
  "Z"       :task-defer-quota
  "u"       :task-undefer
  "l"       :task-start}

 :deliverable
 {"o"       :deliverable-open
  "g"       :deliverable-download
  "w"       :deliverable-works
  "d"       :deliverable-dismiss}

 ; A question asking for the screen.
 :screen
 {"y"       :screen-grant
  "a"       :screen-grant-at
  "l"       :screen-grant-last
  "n"       :screen-deny
  "s"       :screen-ask}

 ; A question asking for a secret (i: its field, s: show it, l: how long it
 ; lasts, e: approve each use, g: give it), or a request to use one (y, n).
 :secret
 {"y"       :secret-approve
  "n"       :secret-deny
  "i"       :secret-value
  "s"       :secret-show
  "l"       :secret-life
  "e"       :secret-each
  "g"       :secret-give}

 ; A message that failed to deliver, or whose recording failed to transcribe.
 :message
 {"r"       :deliver-retry
  "t"       :voice-retry
  "s"       :voice-omit}

 ; While focus is in the Out of quota section.
 :quota
 {"a"       :quota-archive
  "o"       :quota-open-node
  "c"       :quota-resume
  "l"       :quota-login
  "r"       :quota-replace
  "d"       :quota-dismiss
  "p"       :quota-ask-parent
  "y"       :quota-copy-ids
  "t"       :quota-caretaker
  "T"       :quota-caretaker-release}

 :settings
 {"o"       :section-order
  "O"       :section-order-reset
  "n"       :nav-criteria
  "N"       :nav-criteria-reset
  "a"       :nav-order
  "A"       :nav-order-reset
  "c"       :nav-views
  "k"       :nav-kind
  "h"       :nav-near
  "d"       :nav-age
  "r"       :org-render
  "e"       :org-export
  "E"       :org-export-zip
  "p"       :push-toggle
  "t"       :push-test
  "l"       :push-logs
  "b"       :push-brave-setting
  "T"       :toasts-at
  "m"       :animations}

 :verbatim
 {"m"       :verbatim-more}

 ; The Spend page: w, f, m and q show a week, a fortnight, a month or a
 ; quarter; t the table; o and a connect an OpenRouter or Alibaba key.
 :spend
 {"w"       :spend-days-7
  "f"       :spend-days-14
  "m"       :spend-days-30
  "q"       :spend-days-90
  "t"       :spend-table
  "o"       :connect-openrouter
  "a"       :connect-alibaba
  "s"       :sign-in-alibaba}

 ; No key, on purpose (SPC h f says so; M-x still runs them). A test fails
 ; on any other command without a key, and on any button with neither a
 ; command (data-cmd) nor data-keys="none".
 :keyless [:deliverables-unread :deliverables-latest :deliverables-all ; SPC t d cycles them
           :list-show :list-sort                    ; SPC t a, h, o and r set them
           :compose                                 ; i does it, and returns to the box Esc left
           :deferred-launch :deferred-launch-top     ; they start agents: by name only
           :login-open                              ; Tab and Enter reach it in its dialog
           :codex-login-all :codex-login-open :codex-rotation-toggle ; the same, in the Codex accounts dialog
           :deliverable-telegram                    ; by name only, beside the download
           :secret-revoke                           ; cannot be undone: by name only, and it confirms
           :frozen-discard                          ; by name only, beside Copy all
           :bin-restore :bin-purge]}                ; the same, on the Bin page
`,j=h({mode:`normal`,pane:`list`,pending:[],count:``,which:!1,help:!1,palette:null,capture:!1,describe:null,hints:null,anchor:``,used:!1,message:``,tick:0}),Ze=()=>!!(j.hints||j.palette||j.help||j.capture||j.pending.length),M={refresh(){},item:()=>null,view:()=>null,runs:()=>[],context:()=>``},N=new Map;function Qe(e,t,n,r={}){if(N.has(e))throw Error(`command ${e} is defined twice`);N.set(e,{name:e,desc:t,run:n,...r})}var P=h({version:0,path:``,applied:!1,error:``,dismissed:``}),F=null,I=[],$e=new Map,L=new Map;function et(e=null,t=``,n=``){let r=ze(Xe),i=null,a=n;if(e!=null&&!a)try{i=He(r,ze(e),N)}catch(t){if(!(t instanceof w))throw t;a=t.entry?`${t.entry}${tt(e,t.entry)}: ${t.reason}`:t.message}F=i??He(r,null,N),I=Ke(F),$e=new Map,L=new Map,X(),Object.assign(P,{version:F.version,path:t,applied:!!i,error:a})}function tt(e,t){let n=/"(?:[^"\\]|\\.)*"$/.exec(t??``)?.[0],r=/^:[a-z-]+/.exec(t??``)?.[0],i=n??r;if(!i)return``;let a=e.split(`
`).findIndex(e=>e.includes(i));return a<0?``:` (line ${a+1})`}async function nt(e=!1){let t;try{t=await v(`keys`)}catch{return}let n=P.applied;t.exists?et(t.text??``,t.path,t.error?`${t.error}`:``):et(null,t.path),e&&P.applied?G(`Your keys file is applied`):e&&n&&!t.exists&&G(`Your keys file is gone: the built-in keys are in use`)}function rt(e=!1){let t=H();return{insert:e,dialog:t===`dialog`,pane:t,context:t===`dialog`||e?``:M.context()}}function R(e=rt()){let t=`${e.insert}|${e.dialog}|${e.pane}|${e.context}`,n=$e.get(t);return n||$e.set(t,n=Je(F,e)),n}var z=null,B=()=>z??R();function it(e){return P.version,F?(L.has(e)||L.set(e,Ye(F,e,I)),L.get(e)):``}function at(e,t=``,n=``){P.version;let r=I.filter(n=>n.cmd===e&&(!t||n.map===t));return n&&r.some(e=>e.keys===n)?n:r.sort((e,t)=>e.seq.length-t.seq.length)[0]?.keys??``}var ot=()=>(P.version,F?.localleader??[]),st={" ":`SPC`,Enter:`RET`,Escape:`ESC`,Tab:`TAB`,Backspace:`DEL`,ArrowDown:`<down>`,ArrowUp:`<up>`,ArrowLeft:`<left>`,ArrowRight:`<right>`,PageDown:`<next>`,PageUp:`<prior>`,Home:`<home>`,End:`<end>`},ct={Quote:[`'`,`"`],Semicolon:[`;`,`:`],Comma:[`,`,`<`],Period:[`.`,`>`],Slash:[`/`,`?`],Backslash:[`\\`,`|`],BracketLeft:[`[`,`{`],BracketRight:[`]`,`}`],Minus:[`-`,`_`],Equal:[`=`,`+`],Backquote:["`",`~`],Digit1:[`1`,`!`],Digit2:[`2`,`@`],Digit3:[`3`,`#`],Digit4:[`4`,`$`],Digit5:[`5`,`%`],Digit6:[`6`,`^`],Digit7:[`7`,`&`],Digit8:[`8`,`*`],Digit9:[`9`,`(`],Digit0:[`0`,`)`]};function lt(e){return/^Key[A-Z]$/.test(e.code)?e.shiftKey?e.code.slice(3):e.code.slice(3).toLowerCase():ct[e.code]?.[+!!e.shiftKey]}function ut(e){let t=e.key;if([`Shift`,`Control`,`Alt`,`Meta`,`CapsLock`].includes(t)||(e.altKey&&(t=lt(e)??t),t===`Dead`||t===`Unidentified`))return``;e.ctrlKey&&t.length===1&&(t=t.toLowerCase());let n=t in st;t=st[t]??t;let r=``;return e.ctrlKey&&(r+=`C-`),e.altKey&&(r+=`M-`),e.metaKey&&(r+=`s-`),e.shiftKey&&n&&t!==`SPC`&&(r+=`S-`),r+t}var dt=()=>matchMedia(`(max-width: 900px)`).matches,V=()=>document.querySelector(`[role="dialog"]:not(.keys-ui)`);function H(){return V()?`dialog`:dt()?ue.item||le()?`detail`:`list`:j.pane}function ft(e=H()){return e===`dialog`?V():document.querySelector(`[data-pane="${e}"]`)}function U(e){return e instanceof HTMLElement&&(e.matches(`textarea, select, [contenteditable]`)||e.matches(`input`)&&![`checkbox`,`radio`,`button`,`submit`].includes(e.type))}var W=e=>e.getClientRects().length>0&&getComputedStyle(e).visibility!==`hidden`;function pt(e){let t=[...document.querySelectorAll(`[data-cmd="${e}"]`)].filter(W),n=ft(),r=document.activeElement?.closest?.(`[data-scope]`);return t.find(e=>r?.contains(e))??t.find(e=>n?.contains(e))??t[0]}function G(e,t=2200){j.message=e,clearTimeout(mt),mt=setTimeout(()=>j.message=``,t)}var mt,K=e=>(e.pane?e.pane===H():H()!==`dialog`||e.anywhere)&&(!e.when||e.when()),ht=(e,t)=>t.length<e.length&&t.every((t,n)=>e[n]===t),q=e=>N.get(e.cmd);function gt(e){let t=B(),n=new Map;for(let r of t.binds){if(!ht(r.seq,e)||!K(q(r)))continue;let i=r.seq[e.length];r.seq.length===e.length+1?(!n.has(i)||n.get(i).group)&&n.set(i,{key:i,desc:q(r).desc,group:!1}):n.has(i)||n.set(i,{key:i,desc:`+`+(t.labels.get([...e,i].join(` `))??`prefix`),group:!0})}return[...n.values()].sort((e,t)=>vt(e.key).localeCompare(vt(t.key)))}var _t=e=>(P.version,B().labels.get(e)??``),vt=e=>/^[a-z]$/.test(e)?`0`+e:/^[A-Z]$/.test(e)?`1`+e.toLowerCase()+e:`2`+e,yt=()=>R().binds.filter(e=>K(q(e))).map(e=>({...e,desc:q(e).desc})),J=e=>K(e),bt=(e,t=!1)=>(t?I:R().binds).filter(t=>t.cmd===e).map(e=>e.keys);function xt(){return[...N.values()].filter(e=>e.palette!==!1&&J(e)).map(e=>{let t=bt(e.name).slice(0,2);return{name:e.name,label:e.desc,key:t.join(` `),keys:t,run:()=>e.run(1)}})}function St(e,t=1){let n=N.get(e);if(!n)return G(`No command ${e}`);if(!J(n))return G(n.need?`Needs ${n.need}`:`${n.desc}: not here`);Ot(n,t)}function Ct(){X(),j.capture=!0,G(`Describe key: press a key sequence (C-g cancels)`,6e4)}function wt(e,t){if(e.preventDefault(),t===`C-g`&&!j.pending.length)return j.capture=!1,G(`Cancelled`);let n=[...j.pending,t],r=B(),{hit:i,more:a}=A(r,n);a||!i&&I.some(e=>ht(e.seq,n))?(z=r,j.pending=n):(j.capture=!1,X(),G(``),j.describe={keys:n.join(` `)},j.help=`describe`)}function Tt(e){j.describe={cmd:e},j.help=`describe`}function Et(e){if(!e)return null;if(P.version,e.keys){let t=A(R(),e.keys.split(` `)).hit,n=I.filter(n=>n.keys===e.keys&&!(t&&n.map===t.map));return{keys:e.keys,cmd:t?q(t):null,elsewhere:n.map(e=>({desc:q(e).desc,cmd:e.cmd,map:e.map}))}}let t=N.get(e.cmd??``);return t?{cmd:t,here:bt(t.name),all:I.filter(e=>e.cmd===t.name).map(e=>({keys:e.keys,map:e.map})),applies:J(t),keyless:F?.keyless.has(t.name)??!1}:null}var Y;function X(){z=null,j.pending=[],j.count=``,j.which=!1,clearTimeout(Y)}function Dt(e,t){let n=q(e);if(!K(n))return X(),G(n.need?`Needs ${n.need}`:`${n.desc}: not here`);Ot(n,t)}function Ot(e,t){X();try{let n=e.run(t);n instanceof Promise&&n.catch(e=>G(String(e?.message??e)))}catch(e){G(String(e?.message??e))}}function kt(e){if(e.isComposing||e.defaultPrevented)return;let t=ut(e);if(!t||e.metaKey||($(),queueMicrotask(()=>{j.tick++,$()}),j.palette))return;if(j.capture)return wt(e,t);if(j.hints)return Bt(e,t);if(j.help){[`ESC`,`C-g`,`q`,`?`].includes(t)?j.help=!1:j.help===`describe`||(t===`TAB`?j.help=j.help===`all`?`sheet`:`all`:t===`j`||t===`C-d`?document.querySelector(`.keyhelp`)?.scrollBy(0,t===`j`?60:300):(t===`k`||t===`C-u`)&&document.querySelector(`.keyhelp`)?.scrollBy(0,t===`k`?-60:-300)),e.preventDefault();return}let n=document.activeElement;if(U(n))return At(e,t,n);if(t===`RET`&&!j.pending.length&&n instanceof HTMLElement&&n.matches(`a[href], button, summary`)&&!n.matches(`[data-item]`)||!j.pending.length&&n instanceof HTMLInputElement&&n.type===`radio`&&/^<(up|down|left|right)>$/.test(t))return;if(!j.pending.length&&/^[0-9]$/.test(t)&&(t!==`0`||j.count)){j.count+=t,e.preventDefault();return}let r=[...j.pending,t],i=B(),{hit:a,more:o}=A(i,r);if(a&&!o){e.preventDefault(),j.used=!0,Dt(a,Math.max(1,parseInt(j.count||`1`,10)));return}let s=ot().some(e=>{let t=e.split(` `);return r.length<=t.length&&r.every((e,n)=>t[n]===e)});o||s?(e.preventDefault(),j.used=!0,z=i,j.pending=r,gt(r).length||G(`${r.join(` `)}: ${o?`none of its keys apply here now`:`nothing open here has keys of its own`}`,4e3),clearTimeout(Y),Y=setTimeout(()=>j.which=!0,300)):((j.pending.length||j.count)&&(e.preventDefault(),G(ot().find(e=>ht(r,e.split(` `)))&&!M.context()?`${r.join(` `)}: nothing open here has keys of its own`:`${r.join(` `)} is undefined`)),X())}function At(e,t,n){if(t===`ESC`||t===`C-g`||t===`C-[`)return e.preventDefault(),X(),Mt(n);let r=[...j.pending,t],i=z??R(rt(!0)),{hit:a,more:o}=A(i,r);o?(e.preventDefault(),z=i,j.pending=r,clearTimeout(Y),Y=setTimeout(()=>j.which=!0,300)):a?(e.preventDefault(),Dt(a,1)):j.pending.length&&(e.preventDefault(),G(`${r.join(` `)} is undefined`),X())}var Z=null;function Q(e){Z!==e&&(Z?.classList.remove(`kb-field`),Z=e,e?.classList.add(`kb-field`))}function jt(){return Z&&!Z.isConnected&&Q(null),Z&&W(Z)&&!Z.matches(`:disabled`)?Z:null}function Mt(e,t=null){t?t.focus():e.blur(),Q(e),$()}function $(){j.mode=U(document.activeElement)?`insert`:j.anchor?`visual`:`normal`}document.addEventListener(`focusin`,e=>{let t=e.target instanceof Element&&e.target.closest(`[data-pane]`)?.getAttribute(`data-pane`);t&&(j.pane=t),U(document.activeElement)&&Q(null),j.pending.length&&X(),$()}),document.addEventListener(`focusout`,()=>queueMicrotask($));function Nt(e){j.anchor=e,$()}document.addEventListener(`pointerdown`,e=>{let t=e.target instanceof Element&&e.target.closest(`[data-pane]`)?.getAttribute(`data-pane`);t&&(j.pane=t)},!0);var Pt=`a[href], button:not([disabled]), select, input:not([disabled]), textarea:not([disabled]), summary`;function Ft(e){return e?[...e.querySelectorAll(Pt)].filter(W):[]}function It(e,t){let n=Ft(e);if(!n.length)return;let r=n.indexOf(document.activeElement),i=t===1/0?n.length-1:t===-1/0?0:r<0?t>0?0:n.length-1:r+t;i=Math.max(0,Math.min(n.length-1,i)),n[i].focus(),n[i].scrollIntoView({block:`nearest`})}var Lt=`asdfghjkl`;function Rt(e){if(e<=9)return[...Lt].slice(0,e);let t=[];for(let e of Lt)for(let n of Lt)t.push(e+n);return t.slice(0,e)}function zt(e=``,{act:t=null,none:n=`Nothing to click here`}={}){let r=[...(V()??document.body).querySelectorAll(e||Pt+`, [role="button"], [role="checkbox"]`)].filter(e=>{if(!W(e)||e.closest(`[inert], .keys-overlay`))return!1;let t=e.getBoundingClientRect();if(!(t.width>0&&t.height>0&&t.bottom>0&&t.right>0&&t.top<innerHeight&&t.left<innerWidth))return!1;let n=(Math.max(0,t.left)+Math.min(innerWidth,t.right))/2,r=(Math.max(0,t.top)+Math.min(innerHeight,t.bottom))/2,i=document.elementFromPoint(n,r);return!!i&&(i===e||e.contains(i)||i.contains(e))});if(!r.length)return G(n),0;if(e&&r.length===1)return t?t(r[0]):r[0].click(),1;let i=Rt(r.length);return j.hints={act:t,typed:``,marks:r.map((e,t)=>{let n=e.getBoundingClientRect();return{label:i[t],el:e,x:Math.max(0,n.left),y:Math.max(0,n.top)}})},r.length}function Bt(e,t){e.preventDefault();let n=j.hints;if(!n)return;if(t===`ESC`||t===`C-g`)return void(j.hints=null);if(t===`DEL`)return void(n.typed=n.typed.slice(0,-1));if(t.length!==1)return;let r=n.typed+t.toLowerCase(),i=n.marks.filter(e=>e.label.startsWith(r));if(!i.length)return G(`No hint ${r}`);let a=i.find(e=>e.label===r);if(!a)return void(n.typed=r);j.hints=null;let o=a.el;if(n.act)return void n.act(o);U(o)?o.focus():(o.focus({preventScroll:!0}),o.click())}function Vt(e,t,n={}){X();let r=document.activeElement,i=r instanceof HTMLElement&&U(r)?r:null,a=!!n.history,o=n.match===`exact`?`exact`:`orderless`;j.palette={title:e,items:a?b(t,ve()):t,query:``,index:0,history:a,at:-1,draft:``,back:i,match:o,cancel:n.cancel??null}}function Ht(e){if(e.match===`exact`)return we(e.items,e.query);let t=me(e.items,e.query);return e.history?t:e.items.filter(e=>t.includes(e))}function Ut(e=null){let t=j.palette;t&&(j.palette=null,e?(t.history&&ye(he(ve(),e.name??``,t.query)),t.back&&Q(t.back),queueMicrotask(()=>e.run())):(t.back?.isConnected&&(t.back.focus(),$()),t.cancel?.()))}function Wt(e){let t=j.palette;if(!t?.history)return;let n=ve().inputs;t.at<0&&(t.draft=t.query);let r=ge(n,t.at,e,t.draft);if(r.at===t.at)return G(e>0?`No older input`:`No newer input`);t.at=r.at,t.query=r.text,t.index=0}function Gt(e=window){let t=[],n=!1,r=0,i=()=>{e.history.pushState({deskOverlay:!0},``),n=!0},a=()=>{!t.length&&n&&(n=!1,e.history.state?.deskOverlay&&(r++,e.history.back()))};return e.addEventListener(`popstate`,()=>{if(r)return void r--;n&&(n=!1,t.pop()?.(),t.length&&i())}),function(r){let o=()=>r();return t.push(o),n||i(),()=>{let n=t.indexOf(o);n<0||(t.splice(n,1),t.length||e.setTimeout(a,0))}}}var Kt=typeof window==`object`?Gt(window):()=>()=>{},qt=n(`<button data-cmd="sheet-close" class="btn ghost small"> </button>`),Jt=n(`<div class="sheet-wrap svelte-1v8btbv"><button data-keys="none" class="scrim svelte-1v8btbv" aria-label="Close"></button> <div class="sheet svelte-1v8btbv" role="dialog" aria-modal="true"><div class="grab svelte-1v8btbv" aria-hidden="true"></div> <div class="head svelte-1v8btbv"><h3 class="svelte-1v8btbv"> </h3> <!></div> <div class="content"><!></div></div></div>`);function Yt(e,n){u(n,!0);let c=d(n,`open`,15,!1),h=d(n,`done`,3,`Done`),le=d(n,`width`,3,420),v=_(void 0);function ue(e){return document.body.append(e),()=>e.remove()}t(()=>{if(!c())return;let e=document.activeElement;queueMicrotask(()=>ae(v)?.querySelector(`button, select, input, textarea`)?.focus());let t=e=>{e.key===`Escape`&&!Ze()&&!U(document.activeElement)&&(e.stopPropagation(),c(!1))};window.addEventListener(`keydown`,t,!0);let n=Kt(()=>c(!1));return()=>{n(),window.removeEventListener(`keydown`,t,!0),e instanceof HTMLElement&&e.focus()}});var y=ce(),de=g(y),b=e=>{var t=Jt(),u=m(t),d=f(u,2);let p;var g=f(m(d),2),_=m(g),ce=re(_,!0),y=f(_,2),de=e=>{var t=qt(),n=re(t,!0);a(()=>r(n,h())),l(`click`,t,()=>c(!1)),o(e,t)};i(y,e=>{h()&&e(de)}),s(g);var b=f(g,2),fe=m(b);ie(fe,()=>n.children),s(b),s(d),ee(d,e=>te(v,e),()=>ae(v)),s(t),oe(t,()=>ue),a(()=>{ne(d,`aria-label`,n.title),p=se(d,``,p,{"--sheet-width":`${le()??``}px`}),r(ce,n.title)}),l(`click`,u,()=>c(!1)),o(e,t)};i(de,e=>{c()&&e(b)}),o(e,y),p()}c([`click`]);export{Vt as A,zt as B,_t as C,Ht as D,ot as E,G as F,x as G,ut as H,Q as I,jt as L,H as M,ft as N,It as O,St as P,et as R,bt as S,nt as T,U,$ as V,C as W,it as _,Ut as a,P as b,xt as c,M as d,Tt as f,Ft as g,V as h,J as i,Wt as j,kt as k,N as l,Et as m,Kt as n,pt as o,Ct as p,yt as r,Qe as s,Yt as t,gt as u,at as v,Mt as w,j as x,Ze as y,Nt as z};