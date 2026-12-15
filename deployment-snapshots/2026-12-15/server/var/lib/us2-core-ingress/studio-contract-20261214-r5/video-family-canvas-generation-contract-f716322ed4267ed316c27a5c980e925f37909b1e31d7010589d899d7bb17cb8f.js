import { canvasResolveVideoConfig, canvasVideoOptions } from "./video-family-canvas-runtime-dc3c981450ab12cdb4c2b32cb5320dc8d410b83b594e84d96bc496edbf0e5e9b.js";
import { G as canvasFamilyPricing } from "./app-Bs7xdifU.js";
import { videoPromptLimit } from "./video-prompt-limit-76e0cf1036e2449ca3900bd29bb3c202f4c78bd99a5b795d80bc20042a32ebfd.js";
import { appendStudioVideoAspectRatio } from "./studio-video-ratio-20261204-r1-shared-c97c167912fb184250f1fd6ebf32e838c7d2b46425061edb8e78e1eb1e7f145d.js";
import { parseStudioImageCount, studioImageCountLimit } from "./studio-image-quantity-parameters-023e0792cfdf6a4559fb10462c27c1578d38d60b12113d596bed181605d74a5c.js";
import { isStudioMidjourney2, isStudioMjVersioned, prepareStudioMjRequest, studioImageReferenceField as studioContractReferenceField, studioUsagePriceLabel as studioContractUsagePrice } from "./studio-image-contract-shared-08f3d5b03e68b2a74d19fba8f5037f966363796a40f32811dd1baf744e80865d.js";
import { appendMidjourneyNoText } from "./prompt-tools-logic-b8a39d3cb5912e1449b35a933318160c451e94b48c62b28a669f69fc8dc54deb.js";
import{r as _e,A as Kn,D as yt,B as Xt,M as bt,j as q,k as Qt,n as Zt,l as Yt,i as x,O as Qe,Q as st,m as Vn,K as Wn,S as Jn,T as Gn,U as Xn,V as Qn,W as Zn,E as Yn}from"./use-theme-store-BrDbkktA.js";import{S as er,a as tr,c as nr,d as wt,e as rr,f as sr}from"./image-reference-prompt-epjLgCf5.js";import{u as or,G as Et,c as Ae,H as ir,cn as ar}from"./app-Bs7xdifU.js";import{b as Ze,r as lr,e as cr,a as ur}from"./index-BYAO22kP.js";import{d as dr,r as fr}from"./image-utils-DxHEnFTu.js";import{a as pr,s as ze}from"./studio-jobs-Ckt0xKbN.js";function ri({config:e,value:t,onChange:n,capability:r,className:s,fullWidth:o=!1,placeholder:i,onMissingConfig:a}){const{t:c}=or(),f=_e.useId(),[d,p]=_e.useState(!1),h=r==="image"||r==="video"?r:void 0,y=!!h,R=Et(b=>h?b.data:null),O=Et(b=>!!h&&b.loading),U=h?Ze():[],canvasQuote=b=>{
 const selectedConfig=h==="video"?canvasResolveVideoConfig(U,{...e,model:b},R):{...e,model:b};
 const P=h?Qt(U,selectedConfig.model,h):void 0;
 if(!R||!P||!h)return null;
 const N=h==="video"?{...selectedConfig,...Zt(selectedConfig,Yt(U,selectedConfig.model,"video"),"video")}:e;
 return ir(R,P.group,P.model,h,N);
},canOffer=b=>h!=="video"||!b.startsWith("site:")||Number.isFinite(canvasQuote(b)?.amount),familyOptions=h==="video"?canvasVideoOptions(U,e,R,Kn(e,r)):[],familyName=b=>familyOptions.find(option=>option.value===b)?.name||bt(e,b,r),u=_e.useMemo(()=>{if(h==="video")return familyOptions.map(option=>option.value).filter(canOffer);const b=[...new Set([...e.channelMode==="local"&&!r?[t]:[],...Kn(e,r)].filter(N=>!!N))];if(!y)return b;const T=yt(t||"")?.channelId,P=new Map;for(const N of b){if(!canOffer(N))continue;const k=Xt(N);(!P.has(k)||yt(N)?.channelId===T)&&P.set(k,N)}return[...P.values()]},[r,e,t,y,R,U]),g=t&&canOffer(t)?(h==="video"?canvasResolveVideoConfig(U,{...e,model:t},R).model:t):"",E=i||c("settingsPanels.model.select"),w=g?familyName(g):E;return _e.useEffect(()=>{const b=T=>{T.detail!==f&&p(!1)};return window.addEventListener("model-picker-open",b),()=>window.removeEventListener("model-picker-open",b)},[f]),q.jsxs(er,{open:d,value:g,onOpenChange:b=>{b&&!u.length&&e.channelMode==="local"&&a?.(),b&&window.dispatchEvent(new CustomEvent("model-picker-open",{detail:f})),p(b)},onValueChange:n,children:[q.jsxs(tr,{className:Ae("canvas-composer-model-picker h-8 w-fit max-w-full gap-2 rounded-full border border-input bg-transparent px-3 text-sm font-normal shadow-sm transition-colors",o?"w-full min-w-0 justify-start":"min-w-[9rem] justify-start","data-[state=open]:border-ring data-[state=open]:ring-2 data-[state=open]:ring-ring/20",s,y&&"min-h-8 min-w-0 py-1 whitespace-normal data-[size=default]:h-auto"),onMouseDown:b=>b.stopPropagation(),onPointerDown:b=>b.stopPropagation(),title:w,children:[q.jsx(Rt,{model:g}),q.jsx("span",{className:Ae("canvas-model-picker-text min-w-0 flex-1 text-left",y?"whitespace-normal leading-tight [overflow-wrap:anywhere]":"truncate"),children:w})]}),q.jsx(nr,{"data-canvas-no-zoom":!0,className:Ae("z-[1200] w-80 max-w-[calc(100vw-24px)] rounded-xl border border-border/70 bg-popover p-1 shadow-xl",y&&"w-96 [&_[data-radix-select-viewport]]:!min-w-0 [&_[data-radix-select-viewport]>div]:!block"),collisionPadding:y?8:void 0,position:"popper",scrollButtons:!1,align:"start",side:"bottom",sideOffset:6,onPointerDown:b=>b.stopPropagation(),onMouseDown:b=>b.stopPropagation(),children:u.length?u.map(b=>{const T=familyName(b),P=h?Qt(U,b,h):void 0,k=canvasQuote(b),$=!k&&R&&P&&h?studioContractUsagePrice(R,P.group,P.model,h):void 0,z=k?.label??$??(O?"报价加载中":"暂无报价");return q.jsxs(wt,{value:b,textValue:T,"aria-label":y?T:void 0,"aria-description":y?[z,k?.resolution].filter(Boolean).join(" · "):void 0,className:"[&>span:last-child]:min-w-0 [&>span:last-child]:flex-1",children:[q.jsx(Rt,{model:b}),q.jsx("span",{className:Ae("min-w-0 flex-1 text-left",y?"whitespace-normal [overflow-wrap:anywhere]":"truncate"),children:T}),y&&q.jsxs("span",{"aria-hidden":"true",className:"ml-auto min-w-24 shrink-0 whitespace-nowrap text-right text-xs tabular-nums text-muted-foreground",children:[q.jsx("span",{"data-studio-model-price":!0,className:"block",children:z}),k?.resolution&&q.jsx("span",{className:"block text-[10px] opacity-75",children:k.resolution})]})]},b)}):q.jsx(wt,{value:"__empty__",disabled:!0,children:mr(e,r)})})]})}function mr(e,t){const n=t?x.t(`settingsPanels.model.capabilities.${t}`):"";return t&&e.models.length?x.t("settingsPanels.model.assign",{capability:n}):e.models.length?x.t("settingsPanels.model.noMatch",{capability:n}):x.t("settingsPanels.model.addFirst")}function Rt({model:e}){const t=hr(Xt(e));return t?q.jsx("img",{src:`/video-canvas/${t.slice(1)}`,alt:"",className:"size-4 shrink-0 dark:invert"}):q.jsx(rr,{className:"size-4 shrink-0 opacity-70"})}function hr(e){const t=e.toLowerCase();return t.includes("claude")||t.includes("anthropic")?"/icons/claude.svg":t.includes("gemini")||t.includes("google")?"/icons/gemini.svg":t.includes("gpt")||t.includes("openai")?"/icons/openai.svg":t.includes("grok")||t.includes("grok")?"/icons/grok.svg":t.includes("deepseek")||t.includes("deepseek")?"/icons/deepseek.svg":t.includes("glm")||t.includes("glm")?"/icons/glm.svg":""}function en(e,t){return function(){return e.apply(t,arguments)}}const{toString:gr}=Object.prototype,{getPrototypeOf:Z}=Object,{iterator:Ee,toStringTag:tn}=Symbol,be=(({hasOwnProperty:e})=>(t,n)=>e.call(t,n))(Object.prototype),nn=e=>typeof e=="string"&&(e==="__proto__"||e==="constructor"||e==="prototype"),rn=(e,t,n)=>e===Object.prototype||!n&&t===null,yr=e=>{if(!Object.isExtensible(e))return!1;const t=Object.getOwnPropertyNames(e);return Object.getOwnPropertySymbols&&t.push(...Object.getOwnPropertySymbols(e)),t.every(n=>{if(nn(n))return!1;const r=Object.getOwnPropertyDescriptor(e,n);return!!r&&r.configurable&&r.writable===!0})},we=(e,t)=>{let n=e;const r=[];for(;n!=null;){if(r.indexOf(n)!==-1)return!1;r.push(n);const s=Z(n);if(rn(n,s,n===e))return!1;if(be(n,t))return!0;n=s}return!1},br=(e,t)=>e!=null&&we(e,t)?e[t]:void 0,wr=e=>{if(e==null||typeof e!="object"&&typeof e!="function")return e;const t=Z(e);if(t===null&&yr(e))return e;const n=Object.create(null),r=Object.create(null),s=[];let o=e;for(;o!=null&&s.indexOf(o)===-1;){s.push(o);const i=o===e?t:Z(o);if(rn(o,i,o===e))break;const a=Object.getOwnPropertyNames(o);Object.getOwnPropertySymbols&&a.push(...Object.getOwnPropertySymbols(o));for(const c of a)nn(c)||be(r,c)||(n[c]=e[c],r[c]=!0);o=i}return n},ot=(e=>t=>{const n=gr.call(t);return e[n]||(e[n]=n.slice(8,-1).toLowerCase())})(Object.create(null)),I=e=>(e=e.toLowerCase(),t=>ot(t)===e),ke=e=>t=>typeof t===e,{isArray:se}=Array,oe=ke("undefined");function ue(e){return e!==null&&!oe(e)&&e.constructor!==null&&!oe(e.constructor)&&B(e.constructor.isBuffer)&&e.constructor.isBuffer(e)}const sn=I("ArrayBuffer");function Er(e){let t;return typeof ArrayBuffer<"u"&&ArrayBuffer.isView?t=ArrayBuffer.isView(e):t=e&&e.buffer&&sn(e.buffer),t}const Rr=ke("string"),B=ke("function"),on=ke("number"),de=e=>e!==null&&typeof e=="object",Sr=e=>e===!0||e===!1,Ce=e=>{if(!de(e))return!1;const t=Z(e);return(t===null||t===Object.prototype||Z(t)===null)&&!we(e,tn)&&!we(e,Ee)},xr=e=>{if(!de(e)||ue(e))return!1;try{return Object.keys(e).length===0&&Object.getPrototypeOf(e)===Object.prototype}catch{return!1}},Or=I("Date"),Pr=I("File"),_r=e=>!!(e&&typeof e.uri<"u"),Ar=e=>e&&typeof e.getParts<"u",Tr=I("Blob"),Cr=I("FileList"),Ur=I("Set"),Nr=e=>de(e)&&B(e.pipe);function jr(){return typeof globalThis<"u"?globalThis:typeof self<"u"?self:typeof window<"u"?window:typeof global<"u"?global:{}}const St=jr(),xt=typeof St.FormData<"u"?St.FormData:void 0,Dr=e=>{if(!e)return!1;if(xt&&e instanceof xt)return!0;const t=Z(e);if(!t||t===Object.prototype||!B(e.append))return!1;const n=ot(e);return n==="formdata"||n==="object"&&B(e.toString)&&e.toString()==="[object FormData]"},vr=I("URLSearchParams"),[Fr,Lr,kr,qr]=["ReadableStream","Request","Response","Headers"].map(I),Br=e=>e.trim?e.trim():e.replace(/^[\s\uFEFF\xA0]+|[\s\uFEFF\xA0]+$/g,"");function Re(e,t,{allOwnKeys:n=!1}={}){if(e===null||typeof e>"u")return;let r,s;if(typeof e!="object"&&(e=[e]),se(e))for(r=0,s=e.length;r<s;r++)t.call(null,e[r],r,e);else{if(ue(e))return;const o=n?Object.getOwnPropertyNames(e):Object.keys(e),i=o.length;let a;for(r=0;r<i;r++)a=o[r],t.call(null,e[a],a,e)}}function an(e,t){if(ue(e))return null;t=t.toLowerCase();const n=Object.keys(e);let r=n.length,s;for(;r-- >0;)if(s=n[r],t===s.toLowerCase())return s;return null}const ne=typeof globalThis<"u"?globalThis:typeof self<"u"?self:typeof window<"u"?window:global,ln=e=>!oe(e)&&e!==ne;function Ye(...e){const{caseless:t,skipUndefined:n}=ln(this)&&this||{},r={},s=(o,i)=>{if(i==="__proto__"||i==="constructor"||i==="prototype")return;const a=t&&typeof i=="string"&&an(r,i)||i,c=be(r,a)?r[a]:void 0;Ce(c)&&Ce(o)?r[a]=Ye(c,o):Ce(o)?r[a]=Ye({},o):se(o)?r[a]=o.slice():(!n||!oe(o))&&(r[a]=o)};for(let o=0,i=e.length;o<i;o++){const a=e[o];if(!a||ue(a)||(Re(a,s),typeof a!="object"||se(a)))continue;const c=Object.getOwnPropertySymbols(a);for(let f=0;f<c.length;f++){const d=c[f];Qr.call(a,d)&&s(a[d],d)}}return r}const Mr=(e,t,n,{allOwnKeys:r}={})=>(Re(t,(s,o)=>{n&&B(s)?Object.defineProperty(e,o,{__proto__:null,value:en(s,n),writable:!0,enumerable:!0,configurable:!0}):Object.defineProperty(e,o,{__proto__:null,value:s,writable:!0,enumerable:!0,configurable:!0})},{allOwnKeys:r}),e),Ir=e=>(e.charCodeAt(0)===65279&&(e=e.slice(1)),e),$r=(e,t,n,r)=>{e.prototype=Object.create(t.prototype,r),Object.defineProperty(e.prototype,"constructor",{__proto__:null,value:e,writable:!0,enumerable:!1,configurable:!0}),Object.defineProperty(e,"super",{__proto__:null,value:t.prototype}),n&&Object.assign(e.prototype,n)},zr=(e,t,n,r)=>{let s,o,i;const a={};if(t=t||{},e==null)return t;do{for(s=Object.getOwnPropertyNames(e),o=s.length;o-- >0;)i=s[o],(!r||r(i,e,t))&&!a[i]&&(t[i]=e[i],a[i]=!0);e=n!==!1&&Z(e)}while(e&&(!n||n(e,t))&&e!==Object.prototype);return t},Hr=(e,t,n)=>{e=String(e),(n===void 0||n>e.length)&&(n=e.length),n-=t.length;const r=e.indexOf(t,n);return r!==-1&&r===n},Kr=e=>{if(!e)return null;if(se(e))return e;let t=e.length;if(!on(t))return null;const n=new Array(t);for(;t-- >0;)n[t]=e[t];return n},Vr=(e=>t=>e&&t instanceof e)(typeof Uint8Array<"u"&&Z(Uint8Array)),Wr=(e,t)=>{const r=(e&&e[Ee]).call(e);let s;for(;(s=r.next())&&!s.done;){const o=s.value;t.call(e,o[0],o[1])}},Jr=(e,t)=>{let n;const r=[];for(;(n=e.exec(t))!==null;)r.push(n);return r},Gr=I("HTMLFormElement"),Xr=e=>e.toLowerCase().replace(/[-_\s]([a-z\d])(\w*)/g,function(n,r,s){return r.toUpperCase()+s}),{propertyIsEnumerable:Qr}=Object.prototype,Zr=I("RegExp"),cn=(e,t)=>{const n=Object.getOwnPropertyDescriptors(e),r={};Re(n,(s,o)=>{let i;(i=t(s,o,e))!==!1&&(r[o]=i||s)}),Object.defineProperties(e,r)},Yr=e=>{cn(e,(t,n)=>{if(B(e)&&["arguments","caller","callee"].includes(n))return!1;const r=e[n];if(B(r)){if(t.enumerable=!1,"writable"in t){t.writable=!1;return}t.set||(t.set=()=>{throw Error("Can not rewrite read-only method '"+n+"'")})}})},es=(e,t)=>{const n={},r=s=>{s.forEach(o=>{n[o]=!0})};return se(e)?r(e):r(String(e).split(t)),n},ts=()=>{},ns=(e,t)=>e!=null&&Number.isFinite(e=+e)?e:t;function rs(e){return!!(e&&B(e.append)&&e[tn]==="FormData"&&e[Ee])}const ss=e=>{const t=new WeakSet,n=r=>{if(de(r)){if(t.has(r))return;if(ue(r))return r;if(!("toJSON"in r)){t.add(r);let s;if(Ur(r)){s=[];for(const o of r){const i=n(o);!oe(i)&&s.push(i)}}else s=se(r)?[]:{},Re(r,(o,i)=>{const a=n(o);!oe(a)&&(s[i]=a)});return t.delete(r),s}}return r};return n(e)},os=I("AsyncFunction"),is=e=>e&&(de(e)||B(e))&&B(e.then)&&B(e.catch),un=((e,t)=>e?setImmediate:t?((n,r)=>(ne.addEventListener("message",({source:s,data:o})=>{s===ne&&o===n&&r.length&&r.shift()()},!1),s=>{r.push(s),ne.postMessage(n,"*")}))(`axios@${Math.random()}`,[]):n=>setTimeout(n))(typeof setImmediate=="function",B(ne.postMessage)),as=typeof queueMicrotask<"u"?queueMicrotask.bind(ne):typeof process<"u"&&process.nextTick||un,dn=e=>e!=null&&B(e[Ee]),ls=e=>e!=null&&we(e,Ee)&&dn(e),l={isArray:se,isArrayBuffer:sn,isBuffer:ue,isFormData:Dr,isArrayBufferView:Er,isString:Rr,isNumber:on,isBoolean:Sr,isObject:de,isPlainObject:Ce,isEmptyObject:xr,isReadableStream:Fr,isRequest:Lr,isResponse:kr,isHeaders:qr,isUndefined:oe,isDate:Or,isFile:Pr,isReactNativeBlob:_r,isReactNative:Ar,isBlob:Tr,isRegExp:Zr,isFunction:B,isStream:Nr,isURLSearchParams:vr,isTypedArray:Vr,isFileList:Cr,forEach:Re,merge:Ye,extend:Mr,trim:Br,stripBOM:Ir,inherits:$r,toFlatObject:zr,kindOf:ot,kindOfTest:I,endsWith:Hr,toArray:Kr,forEachEntry:Wr,matchAll:Jr,isHTMLForm:Gr,hasOwnProperty:be,hasOwnProp:be,hasOwnInPrototypeChain:we,getSafeProp:br,toSafeFlatObject:wr,reduceDescriptors:cn,freezeMethods:Yr,toObjectSet:es,toCamelCase:Xr,noop:ts,toFiniteNumber:ns,findKey:an,global:ne,isContextDefined:ln,isSpecCompliantForm:rs,toJSONObject:ss,isAsyncFn:os,isThenable:is,setImmediate:un,asap:as,isIterable:dn,isSafeIterable:ls},cs=l.toObjectSet(["age","authorization","content-length","content-type","etag","expires","from","host","if-modified-since","if-unmodified-since","last-modified","location","max-forwards","proxy-authorization","referer","retry-after","user-agent"]),us=e=>{const t={};let n,r,s;return e&&e.split(`
`).forEach(function(i){s=i.indexOf(":"),n=i.substring(0,s).trim().toLowerCase(),r=i.substring(s+1).trim();const a=l.hasOwnProp(t,n);!n||a&&l.hasOwnProp(cs,n)||(n==="set-cookie"?a?t[n].push(r):t[n]=[r]:t[n]=a?t[n]+", "+r:r)}),t};function ds(e){let t=0,n=e.length;for(;t<n;){const r=e.charCodeAt(t);if(r!==9&&r!==32)break;t+=1}for(;n>t;){const r=e.charCodeAt(n-1);if(r!==9&&r!==32)break;n-=1}return t===0&&n===e.length?e:e.slice(t,n)}const fs=new RegExp("[\\u0000-\\u0008\\u000a-\\u001f\\u007f]+","g"),ps=new RegExp("[^\\u0009\\u0020-\\u007e\\u0080-\\u00ff]+","g");function it(e,t){return l.isArray(e)?e.map(n=>it(n,t)):ds(String(e).replace(t,""))}const ms=e=>it(e,fs),hs=e=>it(e,ps);function fn(e){const t=Object.create(null);return l.forEach(e.toJSON(),(n,r)=>{t[r]=hs(n)}),t}const Ot=Symbol("internals");function he(e){return e&&String(e).trim().toLowerCase()}function Ue(e){return e===!1||e==null?e:l.isArray(e)?e.map(Ue):ms(String(e))}function gs(e){const t=Object.create(null),n=/([^\s,;=]+)\s*(?:=\s*([^,;]+))?/g;let r;for(;r=n.exec(e);)t[r[1]]=r[2];return t}const ys=/^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;function He(e){let t=0,n=e.length;for(;t<n;){const r=e.charCodeAt(t);if(r!==9&&r!==32)break;t+=1}for(;n>t;){const r=e.charCodeAt(n-1);if(r!==9&&r!==32)break;n-=1}return t===0&&n===e.length?e:e.slice(t,n)}function bs(e){const t=e.length-1;if(t<1||e.charCodeAt(0)!==34||e.charCodeAt(t)!==34)return e;let n="";for(let r=1;r<t;r++){const s=e.charCodeAt(r);if(s===34||s===92&&(r+=1,r>=t))return e;n+=e[r]}return n}function ws(e){const t=Object.create(null),n=String(e);let r=0,s=!1,o=!1;function i(a){const c=He(n.slice(r,a)),f=c.indexOf("=");if(f<1)return;const d=He(c.slice(0,f));if(!ys.test(d))return;const p=d.toLowerCase();if(p==="__proto__"||p==="constructor"||p==="prototype")return;const h=He(c.slice(f+1));t[p]=bs(h)}for(let a=0;a<n.length;a++){const c=n.charCodeAt(a);s?o?o=!1:c===92?o=!0:c===34&&(s=!1):c===34?s=!0:(c===44||c===59)&&(i(a),r=a+1)}return i(n.length),t}const Es=e=>/^[-_a-zA-Z0-9^`|~,!#$%&'*+.]+$/.test(e.trim());function Ke(e,t,n,r,s){if(l.isFunction(r))return r.call(this,t,n);if(s&&(t=n),!!l.isString(t)){if(l.isString(r))return t.indexOf(r)!==-1;if(l.isRegExp(r))return r.test(t)}}function Rs(e){return e.trim().toLowerCase().replace(/([a-z\d])(\w*)/g,(t,n,r)=>n.toUpperCase()+r)}function Ss(e,t){const n=l.toCamelCase(" "+t);["get","set","has"].forEach(r=>{Object.defineProperty(e,r+n,{__proto__:null,value:function(s,o,i){return this[r].call(this,t,s,o,i)},configurable:!0})})}let L=class{constructor(t){t&&this.set(t)}set(t,n,r){const s=this;function o(a,c,f){const d=he(c);if(!d)return;const p=l.findKey(s,d);(!p||s[p]===void 0||f===!0||f===void 0&&s[p]!==!1)&&(s[p||c]=Ue(a))}const i=(a,c)=>l.forEach(a,(f,d)=>o(f,d,c));if(l.isPlainObject(t)||t instanceof this.constructor)i(t,n);else if(l.isString(t)&&(t=t.trim())&&!Es(t))i(us(t),n);else if(l.isObject(t)&&l.isSafeIterable(t)){let a=Object.create(null),c,f;for(const d of t){if(!l.isArray(d))throw new TypeError("Object iterator must return a key-value pair");f=d[0],l.hasOwnProp(a,f)?(c=a[f],a[f]=l.isArray(c)?[...c,d[1]]:[c,d[1]]):a[f]=d[1]}i(a,n)}else t!=null&&o(n,t,r);return this}get(t,n){if(t=he(t),t){const r=l.findKey(this,t);if(r){const s=this[r];if(!n)return s;if(n===!0)return gs(s);if(l.isFunction(n))return n.call(this,s,r);if(l.isRegExp(n))return n.exec(s);throw new TypeError("parser must be boolean|regexp|function")}}}has(t,n){if(t=he(t),t){const r=l.findKey(this,t);return!!(r&&this[r]!==void 0&&(!n||Ke(this,this[r],r,n)))}return!1}delete(t,n){const r=this;let s=!1;function o(i){if(i=he(i),i){const a=l.findKey(r,i);a&&(!n||Ke(r,r[a],a,n))&&(delete r[a],s=!0)}}return l.isArray(t)?t.forEach(o):o(t),s}clear(t){const n=Object.keys(this);let r=n.length,s=!1;for(;r--;){const o=n[r];(!t||Ke(this,this[o],o,t,!0))&&(delete this[o],s=!0)}return s}normalize(t){const n=this,r={};return l.forEach(this,(s,o)=>{const i=l.findKey(r,o);if(i){n[i]=Ue(s),delete n[o];return}const a=t?Rs(o):String(o).trim();a!==o&&delete n[o],n[a]=Ue(s),r[a]=!0}),this}concat(...t){return this.constructor.concat(this,...t)}toJSON(t){const n=Object.create(null);return l.forEach(this,(r,s)=>{r!=null&&r!==!1&&(n[s]=t&&l.isArray(r)?r.join(", "):r)}),n}[Symbol.iterator](){return Object.entries(this.toJSON())[Symbol.iterator]()}toString(){return Object.entries(this.toJSON()).map(([t,n])=>t+": "+n).join(`
`)}getSetCookie(){const t=this.get("set-cookie");return l.isArray(t)?t:t==null||t===!1?[]:[t]}get[Symbol.toStringTag](){return"AxiosHeaders"}static from(t){return t instanceof this?t:new this(t)}static parseParameters(t){return ws(t)}static concat(t,...n){const r=new this(t);return n.forEach(s=>r.set(s)),r}static accessor(t){const r=(this[Ot]=this[Ot]={accessors:{}}).accessors,s=this.prototype;function o(i){const a=he(i);r[a]||(Ss(s,i),r[a]=!0)}return l.isArray(t)?t.forEach(o):o(t),this}};L.accessor(["Content-Type","Content-Length","Accept","Accept-Encoding","User-Agent","Authorization"]);l.reduceDescriptors(L.prototype,({value:e},t)=>{let n=t[0].toUpperCase()+t.slice(1);return{get:()=>e,set(r){this[n]=r}}});l.freezeMethods(L);const Fe="[REDACTED ****]";function xs(e){if(l.hasOwnProp(e,"toJSON"))return!0;let t=Object.getPrototypeOf(e);for(;t&&t!==Object.prototype;){if(l.hasOwnProp(t,"toJSON"))return!0;t=Object.getPrototypeOf(t)}return!1}function Os(e,t){const n=new Set(t.map(o=>String(o).toLowerCase())),r=[],s=o=>{if(o===null||typeof o!="object"||l.isBuffer(o))return o;if(r.indexOf(o)!==-1)return;o instanceof L&&(o=o.toJSON()),r.push(o);let i;if(l.isArray(o))i=[],o.forEach((a,c)=>{const f=s(a);l.isUndefined(f)||(i[c]=f)});else{if(!l.isPlainObject(o)&&xs(o))return r.pop(),o;i=Object.create(null);for(const[a,c]of Object.entries(o)){const f=n.has(a.toLowerCase())?Fe:s(c);l.isUndefined(f)||(i[a]=f)}}return r.pop(),i};return s(e)}function Pt(e){try{return String(e)}catch{return""}}function Ps(e){return e.errors.map(n=>{try{return n&&n.message?Pt(n.message):Pt(n)}catch{return""}}).filter(Boolean).join("; ")||e.name||"AggregateError"}let m=class pn extends Error{static from(t,n,r,s,o,i){let a=t.message;!a&&l.isArray(t.errors)&&t.errors.length&&(a=Ps(t));const c=new pn(a,n||t.code,r,s,o);return Object.defineProperty(c,"cause",{__proto__:null,value:t,writable:!0,enumerable:!1,configurable:!0}),c.name=t.name,t.status!=null&&c.status==null&&(c.status=t.status),i&&Object.assign(c,i),c}constructor(t,n,r,s,o){super(t),Object.defineProperty(this,"message",{__proto__:null,value:t,enumerable:!0,writable:!0,configurable:!0}),this.name="AxiosError",this.isAxiosError=!0,n&&(this.code=n),r&&(this.config=r),s&&(this.request=s),o&&(this.response=o,this.status=o.status)}toJSON(){const t=this.config,n=t&&l.hasOwnProp(t,"redact")?t.redact:void 0,r=l.isArray(n)&&n.length>0?Os(t,n):l.toJSONObject(t);return{message:this.message,name:this.name,description:this.description,number:this.number,fileName:this.fileName,lineNumber:this.lineNumber,columnNumber:this.columnNumber,stack:this.stack,config:r,code:this.code,status:this.status}}};m.ERR_BAD_OPTION_VALUE="ERR_BAD_OPTION_VALUE";m.ERR_BAD_OPTION="ERR_BAD_OPTION";m.ECONNABORTED="ECONNABORTED";m.ETIMEDOUT="ETIMEDOUT";m.ECONNREFUSED="ECONNREFUSED";m.ERR_NETWORK="ERR_NETWORK";m.ERR_FR_TOO_MANY_REDIRECTS="ERR_FR_TOO_MANY_REDIRECTS";m.ERR_DEPRECATED="ERR_DEPRECATED";m.ERR_BAD_RESPONSE="ERR_BAD_RESPONSE";m.ERR_BAD_REQUEST="ERR_BAD_REQUEST";m.ERR_CANCELED="ERR_CANCELED";m.ERR_NOT_SUPPORT="ERR_NOT_SUPPORT";m.ERR_INVALID_URL="ERR_INVALID_URL";m.ERR_FORM_DATA_DEPTH_EXCEEDED="ERR_FORM_DATA_DEPTH_EXCEEDED";const _s=null,mn=100;function et(e){return l.isPlainObject(e)||l.isArray(e)}function hn(e){return l.endsWith(e,"[]")?e.slice(0,-2):e}function Ve(e,t,n){return e?e.concat(t).map(function(s,o){return s=hn(s),!n&&o?"["+s+"]":s}).join(n?".":""):t}function As(e){return l.isArray(e)&&!e.some(et)}const Ts=l.toFlatObject(l,{},null,function(t){return/^is[A-Z]/.test(t)});function qe(e,t,n){if(!l.isObject(e))throw new TypeError("target must be an object");t=t||new FormData;const r=(g,E)=>{const w=l.getSafeProp(n,g);return l.isUndefined(w)?E:w},s=r("metaTokens",!0),o=r("visitor")||O,i=r("dots",!1),a=r("indexes",!1),c=r("Blob")||typeof Blob<"u"&&Blob,f=r("maxDepth",mn),d=c&&l.isSpecCompliantForm(t),p=[];if(!l.isFunction(o))throw new TypeError("visitor must be a function");function h(g){if(g===null)return"";if(l.isDate(g))return g.toISOString();if(l.isBoolean(g))return g.toString();if(!d&&l.isBlob(g))throw new m("Blob is not supported. Use a Buffer instead.");if(l.isArrayBuffer(g)||l.isTypedArray(g)){if(d&&typeof c=="function")return new c([g]);throw new m("Blob is not supported. Use a Buffer instead.",m.ERR_NOT_SUPPORT)}return g}function y(g){if(g>f)throw new m("Object is too deeply nested ("+g+" levels). Max depth: "+f,m.ERR_FORM_DATA_DEPTH_EXCEEDED)}function R(g,E){if(f===1/0)return JSON.stringify(g);const w=[];return JSON.stringify(g,function(T,P){if(!l.isObject(P))return P;for(;w.length&&w[w.length-1]!==this;)w.pop();return w.push(P),y(E+w.length-1),P})}function O(g,E,w){let b=g;if(l.isReactNative(t)&&l.isReactNativeBlob(g))return t.append(Ve(w,E,i),h(g)),!1;if(g&&!w&&typeof g=="object"){if(l.endsWith(E,"{}"))E=s?E:E.slice(0,-2),g=R(g,1);else if(l.isArray(g)&&As(g)||(l.isFileList(g)||l.endsWith(E,"[]"))&&(b=l.toArray(g)))return E=hn(E),b.forEach(function(P,N){!(l.isUndefined(P)||P===null)&&t.append(a===!0?Ve([E],N,i):a===null?E:E+"[]",h(P))}),!1}return et(g)?!0:(t.append(Ve(w,E,i),h(g)),!1)}const U=Object.assign(Ts,{defaultVisitor:O,convertValue:h,isVisitable:et});function u(g,E,w=0){if(!l.isUndefined(g)){if(y(w),p.indexOf(g)!==-1)throw new Error("Circular reference detected in "+E.join("."));p.push(g),l.forEach(g,function(T,P){(!(l.isUndefined(T)||T===null)&&o.call(t,T,l.isString(P)?P.trim():P,E,U))===!0&&u(T,E?E.concat(P):[P],w+1)}),p.pop()}}if(!l.isObject(e))throw new TypeError("data must be an object");return u(e),t}function _t(e){const t={"!":"%21","'":"%27","(":"%28",")":"%29","~":"%7E","%20":"+"};return encodeURIComponent(e).replace(/[!'()~]|%20/g,function(r){return t[r]})}function at(e,t){this._pairs=[],e&&qe(e,this,t)}const gn=at.prototype;gn.append=function(t,n){this._pairs.push([t,n])};gn.toString=function(t){const n=t?r=>t.call(this,r,_t):_t;return this._pairs.map(function(s){return n(s[0])+"="+n(s[1])},"").join("&")};function Cs(e){return encodeURIComponent(e).replace(/%3A/gi,":").replace(/%24/g,"$").replace(/%2C/gi,",").replace(/%20/g,"+")}function yn(e,t,n){if(!t)return e;e=e||"";const r=l.isFunction(n)?{serialize:n}:n,s=l.getSafeProp(r,"encode")||Cs,o=l.getSafeProp(r,"serialize");let i;if(o?i=o(t,r):i=l.isURLSearchParams(t)?t.toString():new at(t,r).toString(s),i){const a=e.indexOf("#");a!==-1&&(e=e.slice(0,a)),e+=(e.indexOf("?")===-1?"?":"&")+i}return e}const ge=Symbol("internals");function bn(e){return e?e.length:0}function At(e){if(e)for(;e.length&&e[e.length-1]===null;)e.pop()}function ye(e,t){const n=e.handlers,r=bn(n);n!==t.handlersRef?(t.handlersRef=n,t.handlerEntries.clear()):r!==t.handlersLength&&(r?t.handlerEntries.forEach(function(o,i){n[o.index]!==o.handler&&t.handlerEntries.delete(i)}):t.handlerEntries.clear()),t.handlersLength=r}class Tt{constructor(){this.handlers=[],this[ge]={handlersRef:this.handlers,handlersLength:this.handlers.length,handlerEntries:new Map,iterationDepth:0,nextId:0}}use(t,n,r){const s={fulfilled:t,rejected:n,synchronous:r?r.synchronous:!1,runWhen:r?r.runWhen:null},o=this[ge];this.handlers==null&&(this.handlers=[]),ye(this,o);const i=o.nextId++;return this.handlers.push(s),o.handlerEntries.set(i,{handler:s,index:this.handlers.length-1}),o.handlersLength=this.handlers.length,i}eject(t){const n=this[ge];ye(this,n);const r=n.handlerEntries.get(t);if(r){if(n.handlerEntries.delete(t),this.handlers[r.index]!==r.handler)return;this.handlers[r.index]=null,n.iterationDepth||(At(this.handlers),n.handlersLength=this.handlers.length)}}clear(){this.handlers&&(this.handlers=[],ye(this,this[ge]))}forEach(t){const n=this[ge];ye(this,n),n.iterationDepth++;try{l.forEach(this.handlers,function(s){s!==null&&t(s)})}finally{--n.iterationDepth||(ye(this,n),At(this.handlers),n.handlersLength=bn(this.handlers))}}}const lt={silentJSONParsing:!0,forcedJSONParsing:!0,clarifyTimeoutError:!1,legacyInterceptorReqResOrdering:!0,advertiseZstdAcceptEncoding:!1,validateStatusUndefinedResolves:!0},Us=typeof URLSearchParams<"u"?URLSearchParams:at,Ns=typeof FormData<"u"?FormData:null,js=typeof Blob<"u"?Blob:null,Ds={isBrowser:!0,classes:{URLSearchParams:Us,FormData:Ns,Blob:js},protocols:["http","https","file","blob","url","data"]},ct=typeof window<"u"&&typeof document<"u",tt=typeof navigator=="object"&&navigator||void 0,vs=ct&&(!tt||["ReactNative","NativeScript","NS"].indexOf(tt.product)<0),Fs=typeof WorkerGlobalScope<"u"&&self instanceof WorkerGlobalScope&&typeof self.importScripts=="function",Ls=ct&&window.location.href||"http://localhost",ks=Object.freeze(Object.defineProperty({__proto__:null,hasBrowserEnv:ct,hasStandardBrowserEnv:vs,hasStandardBrowserWebWorkerEnv:Fs,navigator:tt,origin:Ls},Symbol.toStringTag,{value:"Module"})),j={...ks,...Ds};function qs(e,t){return qe(e,new j.classes.URLSearchParams,{visitor:function(n,r,s,o){return j.isNode&&l.isBuffer(n)?(this.append(r,n.toString("base64")),!1):o.defaultVisitor.apply(this,arguments)},...t})}const Ct=mn;function wn(e){if(e>Ct)throw new m("FormData field is too deeply nested ("+e+" levels). Max depth: "+Ct,m.ERR_FORM_DATA_DEPTH_EXCEEDED)}function Bs(e){const t=[],n=/[^.[\]]+|\[([^.[\]]*)]/g;let r;for(;(r=n.exec(e))!==null;)wn(t.length),t.push(r[0]==="[]"?"":r[1]||r[0]);return t}function Ms(e){const t={},n=Object.keys(e);let r;const s=n.length;let o;for(r=0;r<s;r++)o=n[r],t[o]=e[o];return t}function En(e){function t(n,r,s,o){wn(o);let i=n[o++];if(i==="__proto__")return!0;const a=Number.isFinite(+i),c=o>=n.length;return i=!i&&l.isArray(s)?s.length:i,c?(l.hasOwnProp(s,i)?s[i]=l.isArray(s[i])?s[i].concat(r):[s[i],r]:s[i]=r,!a):((!l.hasOwnProp(s,i)||!l.isObject(s[i]))&&(s[i]=[]),t(n,r,s[i],o)&&l.isArray(s[i])&&(s[i]=Ms(s[i])),!a)}if(l.isFormData(e)&&l.isFunction(e.entries)){const n={};return l.forEachEntry(e,(r,s)=>{t(Bs(r),s,n,0)}),n}return null}const Rn=Object.freeze(["get","delete","head","options","post","put","patch","purge","link","unlink","query"]),le=(e,t)=>e!=null&&l.hasOwnProp(e,t)?e[t]:void 0;function Is(e,t,n){if(l.isString(e))try{return(t||JSON.parse)(e),l.trim(e)}catch(r){if(r.name!=="SyntaxError")throw r}return(n||JSON.stringify)(e)}const Se={transitional:lt,adapter:["xhr","http","fetch"],transformRequest:[function(t,n){const r=n.getContentType()||"",s=r.indexOf("application/json")>-1,o=l.isObject(t);if(o&&l.isHTMLForm(t)&&(t=new FormData(t)),l.isFormData(t))return s?JSON.stringify(En(t)):t;if(l.isArrayBuffer(t)||l.isBuffer(t)||l.isStream(t)||l.isFile(t)||l.isBlob(t)||l.isReadableStream(t))return t;if(l.isArrayBufferView(t))return t.buffer;if(l.isURLSearchParams(t))return n.setContentType("application/x-www-form-urlencoded;charset=utf-8",!1),t.toString();let a;if(o){const c=le(this,"formSerializer");if(r.indexOf("application/x-www-form-urlencoded")>-1)return qs(t,c).toString();if((a=l.isFileList(t))||r.indexOf("multipart/form-data")>-1){const f=le(this,"env"),d=f&&f.FormData;return qe(a?{"files[]":t}:t,d&&new d,c)}}return o||s?(n.setContentType("application/json",!1),Is(t)):t}],transformResponse:[function(t){const n=le(this,"transitional")||Se.transitional,r=n&&n.forcedJSONParsing,s=le(this,"responseType"),o=s==="json";if(l.isResponse(t)||l.isReadableStream(t))return t;if(t&&l.isString(t)&&(r&&!s||o)){const a=!(n&&n.silentJSONParsing)&&o;try{return JSON.parse(t,le(this,"parseReviver"))}catch(c){if(a)throw c.name==="SyntaxError"?m.from(c,m.ERR_BAD_RESPONSE,this,null,le(this,"response")):c}}return t}],timeout:0,xsrfCookieName:"XSRF-TOKEN",xsrfHeaderName:"X-XSRF-TOKEN",maxContentLength:-1,maxBodyLength:-1,env:{FormData:j.classes.FormData,Blob:j.classes.Blob},validateStatus:function(t){return t>=200&&t<300},headers:{common:{Accept:"application/json, text/plain, */*","Content-Type":void 0}}};l.forEach(Rn,e=>{Se.headers[e]={}});function We(e,t){const n=this||Se,r=t||n,s=L.from(r.headers);let o=r.data;return l.forEach(e,function(a){o=a.call(n,o,s.normalize(),t?t.status:void 0)}),s.normalize(),o}function Sn(e){return!!(e&&e.__CANCEL__)}let xe=class extends m{constructor(t,n,r){super(t??"canceled",m.ERR_CANCELED,n,r),this.name="CanceledError",this.__CANCEL__=!0}};function xn(e,t,n){const r=n.config.validateStatus;!n.status||!r||r(n.status)?e(n):t(new m("Request failed with status code "+n.status,n.status>=400&&n.status<500?m.ERR_BAD_REQUEST:m.ERR_BAD_RESPONSE,n.config,n.request,n))}const $s=/[\t\n\r]/g;function On(e){if(typeof e!="string")return e;let t=0;for(;t<e.length&&e.charCodeAt(t)<=32;)t++;return e.slice(t).replace($s,"")}function Je(e){const t=/^([-+\w]{1,25}):(?:\/\/)?/.exec(e);return t&&t[1]||""}function zs(e,t){e=e||10;const n=new Array(e),r=new Array(e);let s=0,o=0,i;return t=t!==void 0?t:1e3,function(c){const f=Date.now(),d=r[o];i||(i=f),n[s]=c,r[s]=f;let p=o,h=0;for(;p!==s;)h+=n[p++],p=p%e;if(s=(s+1)%e,s===o&&(o=(o+1)%e),f-i<t)return;const y=d&&f-d;return y?Math.round(h*1e3/y):void 0}}function Hs(e,t){let n=0,r=1e3/t,s,o;const i=(d,p=Date.now())=>{n=p,s=null,o&&(clearTimeout(o),o=null),e(...d)};return[(...d)=>{const p=Date.now(),h=p-n;h>=r?i(d,p):(s=d,o||(o=setTimeout(()=>{o=null,i(s)},r-h)))},()=>s&&i(s),(...d)=>i(d)]}const Le=(e,t,n=3)=>{let r=0;const s=zs(50,250);return Hs(o=>{if(!o||!l.isNumber(o.loaded))return;const i=o.loaded,a=o.lengthComputable?o.total:void 0,c=Math.max(0,a!=null?Math.min(i,a):i),f=Math.max(0,c-r),d=s(f);r=Math.max(r,c);const p={loaded:c,total:a,progress:a?c/a:void 0,bytes:f,rate:d||void 0,estimated:d&&a?(a-c)/d:void 0,event:o,lengthComputable:a!=null,[t?"download":"upload"]:!0};e(p)},n)},Ut=(e,t)=>{const n=e!=null;return[r=>t[0]({lengthComputable:n,total:e,loaded:r}),t[1]]},Nt=(e,t=l.asap)=>(...n)=>t(()=>e(...n)),Ks=j.hasStandardBrowserEnv?((e,t)=>n=>(n=new URL(n,j.origin),e.protocol===n.protocol&&e.host===n.host&&(t||e.port===n.port)))(new URL(j.origin),j.navigator&&/(msie|trident)/i.test(j.navigator.userAgent)):()=>!0,Vs=j.hasStandardBrowserEnv?{write(e,t,n,r,s,o,i){if(typeof document>"u")return;const a=[`${e}=${encodeURIComponent(t)}`];l.isNumber(n)&&a.push(`expires=${new Date(n).toUTCString()}`),l.isString(r)&&a.push(`path=${r}`),l.isString(s)&&a.push(`domain=${s}`),o===!0&&a.push("secure"),l.isString(i)&&a.push(`SameSite=${i}`),document.cookie=a.join("; ")},read(e){if(typeof document>"u")return null;const t=document.cookie.split(";");for(let n=0;n<t.length;n++){const r=t[n].replace(/^\s+/,""),s=r.indexOf("=");if(s!==-1&&r.slice(0,s)===e)try{return decodeURIComponent(r.slice(s+1))}catch{return r.slice(s+1)}}return null},remove(e){this.write(e,"",Date.now()-864e5,"/")}}:{write(){},read(){return null},remove(){}};function Ws(e){return typeof e!="string"?!1:/^([a-z][a-z\d+\-.]*:)?\/\//i.test(e)}function Js(e,t){if(!t)return e;let n=e.length;for(;n>0&&e.charCodeAt(n-1)===47;)n--;return e.slice(0,n)+"/"+t.replace(/^\/+/,"")}const Gs=/^https?:(?!\/\/)/i;function Xs(e){return e&&e.replace(/(^|&)([^=&]*=)?[^&]+/g,(t,n,r="")=>`${n}${r}${Fe}`)}function Qs(e){const t=e.replace(/^(https?:\/{0,2})[^/?#]*@/i,`$1${Fe}@`),n=t.indexOf("#"),s=(n===-1?t:t.slice(0,n)).replace(/([?&][^=&#]*=)[^&#]*/g,`$1${Fe}`);return n===-1?s:`${s}#${Xs(t.slice(n+1))}`}function jt(e,t){if(typeof e=="string"){const n=On(e);if(Gs.test(n))throw new m(`Invalid URL ${JSON.stringify(Qs(n))}: missing "//" after protocol`,m.ERR_INVALID_URL,t)}}function Pn(e,t,n,r){jt(t,r);let s=!Ws(t);return e&&(s||n===!1)?(jt(e,r),Js(e,t)):t}const Dt=e=>e instanceof L?{...e}:e,Zs=e=>Object.getOwnPropertySymbols&&Object.getOwnPropertyDescriptor?Object.keys(e).concat(Object.getOwnPropertySymbols(e).filter(t=>Object.getOwnPropertyDescriptor(e,t).enumerable)):Object.keys(e);function ie(e,t){e=e||{},t=t||{};const n=Object.create(null);Object.defineProperty(n,"hasOwnProperty",{__proto__:null,value:Object.prototype.hasOwnProperty,enumerable:!1,writable:!0,configurable:!0});function r(d,p,h,y){return l.isPlainObject(d)&&l.isPlainObject(p)?l.merge.call({caseless:y},d,p):l.isPlainObject(p)?l.merge({},p):l.isArray(p)?p.slice():p}function s(d,p,h,y){if(l.isUndefined(p)){if(!l.isUndefined(d))return r(void 0,d,h,y)}else return r(d,p,h,y)}function o(d,p){if(!l.isUndefined(p))return r(void 0,p)}function i(d,p){if(l.isUndefined(p)){if(!l.isUndefined(d))return r(void 0,d)}else return r(void 0,p)}function a(d){const p=l.hasOwnProp(t,"transitional")?t.transitional:void 0;if(!l.isUndefined(p))if(l.isPlainObject(p)){if(l.hasOwnProp(p,d))return p[d]}else return;const h=l.hasOwnProp(e,"transitional")?e.transitional:void 0;if(l.isPlainObject(h)&&l.hasOwnProp(h,d))return h[d]}function c(d,p,h){if(l.hasOwnProp(t,h))return r(d,p);if(l.hasOwnProp(e,h))return r(void 0,d)}const f={url:o,method:o,data:o,baseURL:i,transformRequest:i,transformResponse:i,paramsSerializer:i,timeout:i,timeoutErrorMessage:i,withCredentials:i,withXSRFToken:i,adapter:i,responseType:i,xsrfCookieName:i,xsrfHeaderName:i,onUploadProgress:i,onDownloadProgress:i,decompress:i,maxContentLength:i,maxBodyLength:i,beforeRedirect:i,transport:i,httpAgent:i,httpsAgent:i,cancelToken:i,socketPath:i,allowedSocketPaths:i,responseEncoding:i,validateStatus:c,headers:(d,p,h)=>s(Dt(d),Dt(p),h,!0)};return l.forEach(Zs({...e,...t}),function(p){if(p==="__proto__"||p==="constructor"||p==="prototype")return;const h=l.hasOwnProp(f,p)?f[p]:s,y=l.hasOwnProp(e,p)?e[p]:void 0,R=l.hasOwnProp(t,p)?t[p]:void 0,O=h(y,R,p);l.isUndefined(O)&&h!==c||(n[p]=O)}),l.hasOwnProp(t,"validateStatus")&&l.isUndefined(t.validateStatus)&&a("validateStatusUndefinedResolves")===!1&&(l.hasOwnProp(e,"validateStatus")?n.validateStatus=r(void 0,e.validateStatus):delete n.validateStatus),n}const Ys=["content-type","content-length"];function eo(e,t,n){if(n!=="content-only"){e.set(t);return}Object.entries(t||{}).forEach(([r,s])=>{Ys.includes(r.toLowerCase())&&e.set(r,s)})}const to=e=>encodeURIComponent(e).replace(/%([0-9A-F]{2})/gi,(t,n)=>String.fromCharCode(parseInt(n,16)));function _n(e){const t=ie({},e),n=h=>l.hasOwnProp(t,h)?t[h]:void 0,r=n("data");let s=n("withXSRFToken");const o=n("xsrfHeaderName"),i=n("xsrfCookieName");let a=n("headers");const c=n("auth"),f=n("baseURL"),d=n("allowAbsoluteUrls"),p=n("url");if(t.headers=a=L.from(a),t.url=yn(Pn(f,p,d,t),n("params"),n("paramsSerializer")),c){const h=l.getSafeProp(c,"username")||"",y=l.getSafeProp(c,"password")||"";try{a.set("Authorization","Basic "+btoa(h+":"+(y?to(y):"")))}catch(R){throw m.from(R,m.ERR_BAD_OPTION_VALUE,e)}}if(l.isFormData(r)){const h=l.getSafeProp(r,"getHeaders");j.hasStandardBrowserEnv||j.hasStandardBrowserWebWorkerEnv||l.isReactNative(r)?a.setContentType(void 0):l.isFunction(h)&&eo(a,h.call(r),n("formDataHeaderPolicy"))}if(j.hasStandardBrowserEnv&&(l.isFunction(s)&&(s=s(t)),s===!0||s==null&&Ks(t.url))){const y=o&&i&&Vs.read(i);y&&a.set(o,y)}return t}const no=typeof XMLHttpRequest<"u",ro=no&&function(e){return new Promise(function(n,r){const s=_n(e);let o=s.data;const i=L.from(s.headers).normalize();let{responseType:a,onUploadProgress:c,onDownloadProgress:f}=s,d,p,h,y,R,O;function U(){y&&y(),R&&R(),s.cancelToken&&s.cancelToken.unsubscribe(d),s.signal&&s.signal.removeEventListener("abort",d)}let u=new XMLHttpRequest;u.open(s.method.toUpperCase(),s.url,!0),u.timeout=s.timeout;function g(w){if(!u)return;if(u.status===0&&(Je(On(s.url))||Je(j.origin))!=="file"&&!(u.responseURL&&u.responseURL.startsWith("file:"))){r(new m("Request aborted",m.ECONNABORTED,e,u)),U(),u=null;return}try{w?O&&O(w):R&&R()}catch(N){setTimeout(()=>{throw N})}if(!u)return;const b=L.from("getAllResponseHeaders"in u&&u.getAllResponseHeaders()),P={data:!a||a==="text"||a==="json"?u.responseText:u.response,status:u.status,statusText:u.statusText,headers:b,config:e,request:u};xn(function(k){n(k),U()},function(k){r(k),U()},P),u=null}"onloadend"in u?u.onloadend=g:u.onreadystatechange=function(){!u||u.readyState!==4||u.status===0&&!(u.responseURL&&u.responseURL.startsWith("file:"))||setTimeout(g)},u.onabort=function(){u&&(r(new m("Request aborted",m.ECONNABORTED,e,u)),U(),u=null)},u.onerror=function(b){const T=b&&b.message?b.message:"Network Error",P=new m(T,m.ERR_NETWORK,e,u);P.event=b||null,r(P),U(),u=null},u.ontimeout=function(){let b=s.timeout?"timeout of "+s.timeout+"ms exceeded":"timeout exceeded";const T=s.transitional||lt;s.timeoutErrorMessage&&(b=s.timeoutErrorMessage),r(new m(b,T.clarifyTimeoutError?m.ETIMEDOUT:m.ECONNABORTED,e,u)),U(),u=null},o===void 0&&i.setContentType(null),"setRequestHeader"in u&&l.forEach(fn(i),function(b,T){u.setRequestHeader(T,b)}),l.isUndefined(s.withCredentials)||(u.withCredentials=!!s.withCredentials),a&&a!=="json"&&(u.responseType=s.responseType),f&&([h,R,O]=Le(f,!0),u.addEventListener("progress",h)),c&&u.upload&&([p,y]=Le(c),u.upload.addEventListener("progress",p),u.upload.addEventListener("loadend",y)),(s.cancelToken||s.signal)&&(d=w=>{u&&(r(!w||w.type?new xe(null,e,u):w),u.abort(),U(),u=null)},s.cancelToken&&s.cancelToken.subscribe(d),s.signal&&(s.signal.aborted?d():s.signal.addEventListener("abort",d)));const E=Je(s.url);if(E&&!j.protocols.includes(E)){r(new m("Unsupported protocol "+E+":",m.ERR_BAD_REQUEST,e)),U();return}u.send(o||null)})},so=(e,t)=>{if(e=e?e.filter(Boolean):[],!t&&!e.length)return;const n=new AbortController;let r=!1;const s=function(c){if(!r){r=!0,i();const f=c instanceof Error?c:this.reason;n.abort(f instanceof m?f:new xe(f instanceof Error?f.message:f))}};let o=t&&setTimeout(()=>{o=null,s(new m(`timeout of ${t}ms exceeded`,m.ETIMEDOUT))},t);const i=()=>{e&&(o&&clearTimeout(o),o=null,e.forEach(c=>{c.unsubscribe?c.unsubscribe(s):c.removeEventListener("abort",s)}),e=null)};e.forEach(c=>{if(!r){if(c.aborted){s.call(c);return}c.addEventListener("abort",s,{once:!0})}});const{signal:a}=n;return a.unsubscribe=()=>l.asap(i),a},oo=function*(e,t){let n=e.byteLength;if(n<t){yield e;return}let r=0,s;for(;r<n;)s=r+t,yield e.slice(r,s),r=s},io=async function*(e,t){for await(const n of ao(e))yield*oo(n,t)},ao=async function*(e){if(e[Symbol.asyncIterator]){yield*e;return}const t=e.getReader();try{for(;;){const{done:n,value:r}=await t.read();if(n)break;yield r}}finally{await t.cancel()}},vt=(e,t,n,r)=>{const s=io(e,t);let o=0,i,a=c=>{i||(i=!0,r&&r(c))};return new ReadableStream({async pull(c){try{const{done:f,value:d}=await s.next();if(f){a(),c.close();return}let p=d.byteLength;if(n){let h=o+=p;n(h)}c.enqueue(new Uint8Array(d))}catch(f){throw a(f),f}},cancel(c){return a(c),s.return()}},{highWaterMark:2})},Ft=e=>e>=48&&e<=57||e>=65&&e<=70||e>=97&&e<=102,An=(e,t,n)=>t+2<n&&Ft(e.charCodeAt(t+1))&&Ft(e.charCodeAt(t+2)),Lt=e=>e<=57?e-48:(e&223)-55,lo=e=>e>=65&&e<=90||e>=97&&e<=122||e>=48&&e<=57||e===43||e===47||e===45||e===95,co=e=>e===9||e===10||e===12||e===13||e===32,uo=e=>{const t=Math.floor(e/4),n=e%4;return t*3+(n===2?1:n===3?2:0)},fo=e=>{const t=e.length;let n=0;return t>0&&e.charCodeAt(t-1)===61&&(n++,t>1&&e.charCodeAt(t-2)===61&&n++),Math.floor((t-n)*3/4)},po=e=>{const t=e.length;let n=0,r=0,s=!1;for(let o=0;o<t;o++){let i=e.charCodeAt(o);if(i===37&&An(e,o,t)&&(i=Lt(e.charCodeAt(o+1))*16+Lt(e.charCodeAt(o+2)),o+=2),!co(i)){if(i===61){r++;continue}if(!lo(i)||r>0){s=!0;continue}n++}}return s||r>2||r>0&&(n+r)%4!==0||n%4===1?fo(e):uo(n)},mo=(e,t)=>{if(!e||typeof e!="string"||!e.startsWith("data:"))return 0;const n=e.indexOf(",");if(n<0)return 0;const r=e.slice(5,n),s=e.slice(n+1);if(/;base64/i.test(r))return t(s);let i=0;for(let a=0,c=s.length;a<c;a++){const f=s.charCodeAt(a);if(f===37&&An(s,a,c))i+=1,a+=2;else if(f<128)i+=1;else if(f<2048)i+=2;else if(f>=55296&&f<=56319&&a+1<c){const d=s.charCodeAt(a+1);d>=56320&&d<=57343?(i+=4,a++):i+=3}else i+=3}return i};function ho(e){const t=typeof e=="string"?e.indexOf("#"):-1;return mo(t===-1?e:e.slice(0,t),po)}const ut="1.20.0",kt=64*1024,go={cache:"default",redirect:"follow",referrer:"about:client",referrerPolicy:"",mode:"cors",integrity:"",keepalive:!1,priority:"auto",window:null},{isFunction:Te}=l,yo=e=>encodeURIComponent(e).replace(/%([0-9A-F]{2})/gi,(t,n)=>String.fromCharCode(parseInt(n,16))),qt=e=>{if(!l.isString(e))return e;try{return decodeURIComponent(e)}catch{return e}},Bt=(e,...t)=>{try{return!!e(...t)}catch{return!1}},bo=e=>{const t=e.indexOf("://");let n=e;return t!==-1&&(n=n.slice(t+3)),n.includes("@")||n.includes(":")},wo=e=>{const t=l.global!==void 0&&l.global!==null?l.global:globalThis,{ReadableStream:n,TextEncoder:r}=t;e=l.merge.call({skipUndefined:!0},{Request:t.Request,Response:t.Response},e);const{fetch:s,Request:o,Response:i}=e,a=s?Te(s):typeof fetch=="function",c=Te(o),f=Te(i);if(!a)return!1;const d=a&&Te(n),p=a&&(typeof r=="function"?(u=>g=>u.encode(g))(new r):async u=>new Uint8Array(await new o(u).arrayBuffer())),h=c&&d&&Bt(()=>{let u=!1;const g=new o(j.origin,{body:new n,method:"POST",get duplex(){return u=!0,"half"}}),E=g.headers.has("Content-Type");return g.body!=null&&g.body.cancel(),u&&!E}),y=f&&d&&Bt(()=>l.isReadableStream(new i("").body)),R={stream:y&&(u=>u.body)};a&&["text","arrayBuffer","blob","formData","stream"].forEach(u=>{!R[u]&&(R[u]=(g,E)=>{let w=g&&g[u];if(w)return w.call(g);throw new m(`Response type '${u}' is not supported`,m.ERR_NOT_SUPPORT,E)})});const O=async u=>{if(u==null)return 0;if(l.isBlob(u))return u.size;if(l.isSpecCompliantForm(u))return(await new o(j.origin,{method:"POST",body:u}).arrayBuffer()).byteLength;if(l.isArrayBufferView(u)||l.isArrayBuffer(u))return u.byteLength;if(l.isURLSearchParams(u)&&(u=u+""),l.isString(u))return(await p(u)).byteLength},U=async(u,g)=>{const E=l.toFiniteNumber(u.getContentLength());return E??O(g)};return async u=>{let{url:g,method:E,data:w,signal:b,cancelToken:T,timeout:P,onDownloadProgress:N,onUploadProgress:k,responseType:$,headers:z,withCredentials:G="same-origin",fetchOptions:Me,maxContentLength:K,maxBodyLength:Oe,maxRedirects:In}=_n(u);const fe=l.isNumber(K)&&K>-1,Ie=l.isNumber(Oe)&&Oe>-1,$n=_=>l.hasOwnProp(u,_)?u[_]:void 0;let ft=s||fetch;$=$?($+"").toLowerCase():"text";let X=so([b,T&&T.toAbortSignal()],P),D=null;const Y=X&&X.unsubscribe&&(()=>{X.unsubscribe()});let ae,pe=null;const pt=()=>new m("Request body larger than maxBodyLength limit",m.ERR_BAD_REQUEST,u,D);try{let _;const M=$n("auth");if(M){const S=l.getSafeProp(M,"username")||"",v=l.getSafeProp(M,"password")||"";_={username:S,password:v}}if(bo(g)){const S=new URL(g,j.origin);if(!_&&(S.username||S.password)){const v=qt(S.username),Q=qt(S.password);_={username:v,password:Q}}(S.username||S.password)&&(S.username="",S.password="",g=S.href)}if(_&&(z.delete("authorization"),z.set("Authorization","Basic "+btoa(yo((_.username||"")+":"+(_.password||""))))),fe&&typeof g=="string"&&g.startsWith("data:")&&ho(g)>K)throw new m("maxContentLength size of "+K+" exceeded",m.ERR_BAD_RESPONSE,u,D);if(Ie&&E!=="get"&&E!=="head"){const S=await O(w);if(typeof S=="number"&&isFinite(S)&&(ae=S,S>Oe))throw pt()}const Pe=Ie&&(l.isReadableStream(w)||l.isStream(w)),mt=(S,v,Q)=>vt(S,kt,ee=>{if(Ie&&ee>Oe)throw pe=pt();v&&v(ee)},Q);if(h&&E!=="get"&&E!=="head"&&(k||Pe)){if(ae=ae??await U(z,w),ae!==0||Pe){let S=new o(g,{method:"POST",body:w,duplex:"half"}),v;if(l.isFormData(w)&&(v=S.headers.get("content-type"))&&z.setContentType(v),S.body){const[Q,ee]=k&&Ut(ae,Le(Nt(k)))||[];w=mt(S.body,Q,ee)}}}else if(Pe&&!c&&d&&E!=="get"&&E!=="head")w=mt(w);else if(Pe&&c&&!h&&E!=="get"&&E!=="head")throw new m("Stream request bodies are not supported by the current fetch implementation",m.ERR_NOT_SUPPORT,u,D);l.isString(G)||(G=G?"include":"omit");const zn=c&&"credentials"in o.prototype;if(l.isFormData(w)){const S=z.getContentType();S&&/^multipart\/form-data/i.test(S)&&!/boundary=/i.test(S)&&z.delete("content-type")}z.set("User-Agent","axios/"+ut,!1);const H=Me==null?Me:Object.assign(Object.create(null),Me);H&&(delete H.body,delete H.headers,delete H.method,delete H.signal,delete H.duplex,delete H.credentials);const V=Object.assign(Object.create(null),H,{signal:X,method:E.toUpperCase(),headers:fn(z.normalize()),body:w,duplex:"half",credentials:zn?G:void 0});c&&(l.forEach(go,(S,v)=>{V[v]===void 0&&(V[v]=S)}),V.signal===void 0&&(V.signal=null),V.body===void 0&&(V.body=null)),In===0&&(V.redirect="manual",H&&(H.redirect="manual")),D=c&&new o(g,V);let W=await(c?ft(D,H):ft(g,V));const ht=L.from(W.headers);if(fe){const S=l.toFiniteNumber(ht.getContentLength());if(S!=null&&S>K)throw new m("maxContentLength size of "+K+" exceeded",m.ERR_BAD_RESPONSE,u,D)}const $e=y&&($==="stream"||$==="response");if(y&&W.body&&(N||fe||$e&&Y)){const S={};["status","statusText","headers"].forEach(me=>{S[me]=W[me]});const v=l.toFiniteNumber(ht.getContentLength()),[Q,ee]=N&&Ut(v,Le(Nt(N),!0))||[];let gt=0;const Hn=me=>{if(fe&&(gt=me,gt>K))throw new m("maxContentLength size of "+K+" exceeded",m.ERR_BAD_RESPONSE,u,D);Q&&Q(me)};W=new i(vt(W.body,kt,Hn,()=>{ee&&ee(),Y&&Y()}),S)}$=$||"text";let J=await R[l.findKey(R,$)||"text"](W,u);if(fe&&!y&&!$e){let S;if(J!=null&&(typeof J.byteLength=="number"?S=J.byteLength:typeof J.size=="number"?S=J.size:typeof J=="string"&&(S=typeof r=="function"?new r().encode(J).byteLength:J.length)),typeof S=="number"&&S>K)throw new m("maxContentLength size of "+K+" exceeded",m.ERR_BAD_RESPONSE,u,D)}return!$e&&Y&&Y(),await new Promise((S,v)=>{xn(S,v,{data:J,headers:L.from(W.headers),status:W.status,statusText:W.statusText,config:u,request:D})})}catch(_){if(Y&&Y(),X&&X.aborted&&X.reason instanceof m){const M=X.reason;throw M.config=u,D&&(M.request=D),_!==M&&Object.defineProperty(M,"cause",{__proto__:null,value:_,writable:!0,enumerable:!1,configurable:!0}),M}if(pe)throw D&&!pe.request&&(pe.request=D),pe;if(_ instanceof m)throw D&&!_.request&&(_.request=D),_;if(_&&_.name==="TypeError"&&/Load failed|fetch/i.test(_.message)){const M=new m("Network Error",m.ERR_NETWORK,u,D,_&&_.response);throw Object.defineProperty(M,"cause",{__proto__:null,value:_.cause||_,writable:!0,enumerable:!1,configurable:!0}),M}throw m.from(_,_&&_.code,u,D,_&&_.response)}}},Eo=new Map,Tn=e=>{let t=e&&e.env||{};const{fetch:n,Request:r,Response:s}=t,o=[r,s,n];let i=o.length,a=i,c,f,d=Eo;for(;a--;)c=o[a],f=d.get(c),f===void 0&&d.set(c,f=a?new Map:wo(t)),d=f;return f};Tn();const dt={http:_s,xhr:ro,fetch:{get:Tn}};l.forEach(dt,(e,t)=>{if(e){try{Object.defineProperty(e,"name",{__proto__:null,value:t})}catch{}Object.defineProperty(e,"adapterName",{__proto__:null,value:t})}});const Mt=e=>`- ${e}`,Ro=e=>l.isFunction(e)||e===null||e===!1;function So(e,t){e=l.isArray(e)?e:[e];const{length:n}=e;let r,s;const o={};for(let i=0;i<n;i++){r=e[i];let a;if(s=r,!Ro(r)&&(s=dt[(a=String(r)).toLowerCase()],s===void 0))throw new m(`Unknown adapter '${a}'`);if(s&&(l.isFunction(s)||(s=s.get(t))))break;o[a||"#"+i]=s}if(!s){const i=Object.entries(o).map(([c,f])=>`adapter ${c} `+(f===!1?"is not supported by the environment":"is not available in the build"));let a=n?i.length>1?`since :
`+i.map(Mt).join(`
`):" "+Mt(i[0]):"as no adapter specified";throw new m("There is no suitable adapter to dispatch the request "+a,m.ERR_NOT_SUPPORT)}return s}const Cn={getAdapter:So,adapters:dt};function Ge(e){if(e.cancelToken&&e.cancelToken.throwIfRequested(),e.signal&&e.signal.aborted)throw new xe(null,e)}function Xe(e){const t=l.toSafeFlatObject(e);return Ge(t),t.headers=L.from(l.getSafeProp(t,"headers")),t.data=We.call(t,t.transformRequest),["post","put","patch"].indexOf(t.method)!==-1&&t.headers.setContentType("application/x-www-form-urlencoded",!1),Cn.getAdapter(t.adapter||Se.adapter,t)(t).then(function(s){Ge(t),t.response=s;try{s.data=We.call(t,t.transformResponse,s)}finally{delete t.response}return s.headers=L.from(s.headers),s},function(s){if(!Sn(s)&&(Ge(t),s&&s.response)){t.response=s.response;try{s.response.data=We.call(t,t.transformResponse,s.response)}finally{delete t.response}s.response.headers=L.from(s.response.headers)}return Promise.reject(s)})}const Be={};["object","boolean","number","function","string","symbol"].forEach((e,t)=>{Be[e]=function(r){return typeof r===e||"a"+(t<1?"n ":" ")+e}});const It={};Be.transitional=function(t,n,r){function s(o,i){return"[Axios v"+ut+"] Transitional option '"+o+"'"+i+(r?". "+r:"")}return(o,i,a)=>{if(t===!1)throw new m(s(i," has been removed"+(n?" in "+n:"")),m.ERR_DEPRECATED);return n&&!It[i]&&(It[i]=!0,console.warn(s(i," has been deprecated since v"+n+" and will be removed in the near future"))),t?t(o,i,a):!0}};Be.spelling=function(t){return(n,r)=>(console.warn(`${r} is likely a misspelling of ${t}`),!0)};function xo(e,t,n){if(typeof e!="object"||e===null)throw new m("options must be an object",m.ERR_BAD_OPTION_VALUE);const r=Object.keys(e);let s=r.length;for(;s-- >0;){const o=r[s],i=Object.prototype.hasOwnProperty.call(t,o)?t[o]:void 0;if(i){const a=e[o],c=a===void 0||i(a,o,e);if(c!==!0)throw new m("option "+o+" must be "+c,m.ERR_BAD_OPTION_VALUE);continue}if(n!==!0)throw new m("Unknown option "+o,m.ERR_BAD_OPTION)}}const Ne={assertOptions:xo,validators:Be},F=Ne.validators;let re=class{constructor(t){this.defaults=t||{},this.interceptors={request:new Tt,response:new Tt}}async request(t,n){try{return await this._request(t,n)}catch(r){if(r instanceof Error)try{let s={};Error.captureStackTrace?Error.captureStackTrace(s):s=new Error;const o=s.stack;let i="";if(typeof o=="string"){const a=o.indexOf(`
`);i=a===-1?"":o.slice(a+1)}if(!r.stack)r.stack=i;else if(i){const a=i.indexOf(`
`),c=a===-1?-1:i.indexOf(`
`,a+1),f=c===-1?"":i.slice(c+1);String(r.stack).endsWith(f)||(r.stack+=`
`+i)}}catch{}throw r}}_request(t,n){typeof t=="string"?(n=n||{},n.url=t):n=t||{},n=ie(this.defaults,n);const{transitional:r,paramsSerializer:s,headers:o}=n;r!==void 0&&Ne.assertOptions(r,{silentJSONParsing:F.transitional(F.boolean),forcedJSONParsing:F.transitional(F.boolean),clarifyTimeoutError:F.transitional(F.boolean),legacyInterceptorReqResOrdering:F.transitional(F.boolean),advertiseZstdAcceptEncoding:F.transitional(F.boolean),validateStatusUndefinedResolves:F.transitional(F.boolean)},!1),s!=null&&(l.isFunction(s)?n.paramsSerializer={serialize:s}:Ne.assertOptions(s,{encode:F.function,serialize:F.function},!0)),n.allowAbsoluteUrls!==void 0||(this.defaults.allowAbsoluteUrls!==void 0?n.allowAbsoluteUrls=this.defaults.allowAbsoluteUrls:n.allowAbsoluteUrls=!0),Ne.assertOptions(n,{baseUrl:F.spelling("baseURL"),withXsrfToken:F.spelling("withXSRFToken")},!0),n.method=(l.getSafeProp(n,"method")||l.getSafeProp(this.defaults,"method")||"get").toLowerCase();let i=o&&l.merge(o.common,o[n.method]);o&&l.forEach(Rn.concat("common"),R=>{delete o[R]}),n.headers=L.concat(i,o);const a=[];let c=!0;this.interceptors.request.forEach(function(O){if(typeof O.runWhen=="function"&&O.runWhen(n)===!1)return;c=c&&O.synchronous;const U=n.transitional||lt;U&&U.legacyInterceptorReqResOrdering?a.unshift(O.fulfilled,O.rejected):a.push(O.fulfilled,O.rejected)});const f=[];this.interceptors.response.forEach(function(O){f.push(O.fulfilled,O.rejected)});let d,p=0,h;if(!c){const R=[Xe.bind(this),void 0];for(R.unshift(...a),R.push(...f),h=R.length,d=Promise.resolve(n);p<h;)d=d.then(R[p++],R[p++]);return d}h=a.length;let y=n;for(;p<h;){const R=a[p++],O=a[p++];try{y=R?R(y):y}catch(U){if(!O){d=Promise.reject(U);break}try{const u=O.call(this,U);l.isThenable(u)&&(d=Promise.resolve(u).then(()=>Xe.call(this,y)))}catch(u){d=Promise.reject(u)}break}}if(!d)try{d=Xe.call(this,y)}catch(R){d=Promise.reject(R)}for(p=0,h=f.length;p<h;)d=d.then(f[p++],f[p++]);return d}getUri(t){t=ie(this.defaults,t);const n=Pn(t.baseURL,t.url,t.allowAbsoluteUrls,t);return yn(n,t.params,t.paramsSerializer)}};l.forEach(["delete","get","head","options"],function(t){re.prototype[t]=function(n,r){return this.request(ie(r||{},{method:t,url:n,data:r&&l.hasOwnProp(r,"data")?r.data:void 0}))}});l.forEach(["post","put","patch","query"],function(t){function n(r){return function(o,i,a){return this.request(ie(a||{},{method:t,headers:r?{"Content-Type":"multipart/form-data"}:{},url:o,data:i}))}}re.prototype[t]=n(),t!=="query"&&(re.prototype[t+"Form"]=n(!0))});let Oo=class Un{constructor(t){if(typeof t!="function")throw new TypeError("executor must be a function.");let n;this.promise=new Promise(function(o){n=o});const r=this;this.promise.then(s=>{if(!r._listeners)return;let o=r._listeners.length;for(;o-- >0;)r._listeners[o](s);r._listeners=null}),this.promise.then=s=>{let o;const i=new Promise(a=>{r.subscribe(a),o=a}).then(s);return i.cancel=function(){r.unsubscribe(o)},i},t(function(o,i,a){r.reason||(r.reason=new xe(o,i,a),n(r.reason))})}throwIfRequested(){if(this.reason)throw this.reason}subscribe(t){if(this.reason){t(this.reason);return}this._listeners?this._listeners.push(t):this._listeners=[t]}unsubscribe(t){if(!this._listeners)return;const n=this._listeners.indexOf(t);n!==-1&&this._listeners.splice(n,1)}toAbortSignal(){const t=new AbortController,n=r=>{t.abort(r)};return this.subscribe(n),t.signal.unsubscribe=()=>this.unsubscribe(n),t.signal}static source(){let t;return{token:new Un(function(s){t=s}),cancel:t}}};function Po(e){return function(n){return e.apply(null,n)}}function _o(e){return l.isObject(e)&&e.isAxiosError===!0}const je={Continue:100,SwitchingProtocols:101,Processing:102,EarlyHints:103,Ok:200,Created:201,Accepted:202,NonAuthoritativeInformation:203,NoContent:204,ResetContent:205,PartialContent:206,MultiStatus:207,AlreadyReported:208,ImUsed:226,MultipleChoices:300,MovedPermanently:301,Found:302,SeeOther:303,NotModified:304,UseProxy:305,Unused:306,TemporaryRedirect:307,PermanentRedirect:308,BadRequest:400,Unauthorized:401,PaymentRequired:402,Forbidden:403,NotFound:404,MethodNotAllowed:405,NotAcceptable:406,ProxyAuthenticationRequired:407,RequestTimeout:408,Conflict:409,Gone:410,LengthRequired:411,PreconditionFailed:412,PayloadTooLarge:413,ContentTooLarge:413,UriTooLong:414,UnsupportedMediaType:415,RangeNotSatisfiable:416,ExpectationFailed:417,ImATeapot:418,MisdirectedRequest:421,UnprocessableEntity:422,UnprocessableContent:422,Locked:423,FailedDependency:424,TooEarly:425,UpgradeRequired:426,PreconditionRequired:428,TooManyRequests:429,RequestHeaderFieldsTooLarge:431,UnavailableForLegalReasons:451,InternalServerError:500,NotImplemented:501,BadGateway:502,ServiceUnavailable:503,GatewayTimeout:504,HttpVersionNotSupported:505,VariantAlsoNegotiates:506,InsufficientStorage:507,LoopDetected:508,NotExtended:510,NetworkAuthenticationRequired:511,WebServerReturnsAnUnknownError:520,WebServerIsDown:521,ConnectionTimedOut:522,OriginIsUnreachable:523,TimeoutOccurred:524,SslHandshakeFailed:525,InvalidSslCertificate:526};Object.entries(je).forEach(([e,t])=>{je[t]===void 0&&(je[t]=e)});function Nn(e){const t=new re(e),n=en(re.prototype.request,t);return l.extend(n,re.prototype,t,{allOwnKeys:!0}),l.extend(n,t,null,{allOwnKeys:!0}),n.create=function(s){return Nn(ie(e,s))},n}const A=Nn(Se);A.Axios=re;A.CanceledError=xe;A.CancelToken=Oo;A.isCancel=Sn;A.VERSION=ut;A.toFormData=qe;A.AxiosError=m;A.Cancel=A.CanceledError;A.all=function(t){return Promise.all(t)};A.spread=Po;A.isAxiosError=_o;A.mergeConfig=ie;A.AxiosHeaders=L;A.formToJSON=e=>En(l.isHTMLForm(e)?new FormData(e):e);A.getAdapter=Cn.getAdapter;A.HttpStatusCode=je;A.default=A;const{Axios:ai,AxiosError:li,CanceledError:ci,isCancel:ui,CancelToken:di,VERSION:fi,all:pi,Cancel:mi,isAxiosError:hi,spread:gi,toFormData:yi,AxiosHeaders:bi,HttpStatusCode:wi,formToJSON:Ei,getAdapter:Ri,mergeConfig:Si,create:xi}=A;function Ao(e,t=!1){const n={};return t&&(n["Content-Type"]="application/json"),{...n,...e}}function nt(e,t){return/^https?:/i.test(t)?Qe(t):st(e.baseUrl,t.startsWith("/")?t:`/${t}`)}function To(e,t){const n=async(r,s,o,i)=>{const a=typeof FormData<"u"&&o instanceof FormData;return(await A.request({method:r,url:nt(e,s),data:r==="post"?o:void 0,params:i?.params,headers:Ao({Authorization:`Bearer ${e.apiKey}`,...i?.headers},r==="post"&&!a&&o!==void 0),responseType:i?.responseType||"json",signal:t?.signal})).data};return{url:r=>nt(e,r),post:(r,s,o)=>n("post",r,s,o),get:(r,s)=>n("get",r,void 0,s)}}function Co(e,t){return async n=>(await A.request({...n,url:nt(e,n.url),signal:t?.signal})).data}function jn(e,t){return new Promise((n,r)=>{if(t?.aborted){r(new DOMException("Aborted","AbortError"));return}const s=setTimeout(n,e);t?.addEventListener("abort",()=>{clearTimeout(s),r(new DOMException("Aborted","AbortError"))},{once:!0})})}function Uo(e){return async function(n,r,s){const o=s?.intervalMs??2500,i=s?.timeoutMs??3e5,a=performance.now()+i;for(;;){if(e?.aborted)throw new DOMException("Aborted","AbortError");const c=r(await n());if(c!=null&&c!==!1)return c;if(performance.now()>=a)throw new Error(x.t("modelPlugin.pollTimeout"));await jn(o,e)}}}async function No(e){const{config:t}=e,n=To(t,{signal:e.signal}),r=Co(t,{signal:e.signal}),s=Uo(e.signal),o=new Function("prompt","images","videos","audios","messages","params","model","baseUrl","apiKey","systemPrompt","reasoningEffort","http","request","poll","sleep","signal","onDelta",`"use strict"; return (async () => {
${e.script}
})();`);try{return await o(e.prompt||"",e.images||[],e.videos||[],e.audios||[],e.messages||[],e.params||{},t.model,t.baseUrl,t.apiKey,t.systemPrompt||"",t.reasoningEffort,n,r,s,i=>jn(i,e.signal),e.signal,e.onDelta)}catch(i){if(i instanceof DOMException&&i.name==="AbortError"||A.isCancel(i))throw i;const a=i instanceof Error?i.message:String(i);throw new Error(x.t("modelPlugin.executionFailed",{message:a}))}}function jo(){return[{name:"prompt",type:"string",desc:x.t("modelPlugin.variables.prompt"),capabilities:["image","video","audio"]},{name:"images",type:"string[]",desc:x.t("modelPlugin.variables.images"),capabilities:["image","video"]},{name:"videos",type:"File[]",desc:x.t("modelPlugin.variables.videos"),capabilities:["video"]},{name:"audios",type:"File[]",desc:x.t("modelPlugin.variables.audios"),capabilities:["video"]},{name:"messages",type:"{ role, content }[]",desc:x.t("modelPlugin.variables.messages"),capabilities:["text"]},{name:"params",type:"object",desc:x.t("modelPlugin.variables.params")},{name:"model",type:"string",desc:x.t("modelPlugin.variables.model")},{name:"baseUrl",type:"string",desc:x.t("modelPlugin.variables.baseUrl")},{name:"apiKey",type:"string",desc:x.t("modelPlugin.variables.apiKey")},{name:"systemPrompt",type:"string",desc:x.t("modelPlugin.variables.systemPrompt")},{name:"reasoningEffort",type:'"auto" | "low" | "medium" | "high" | "xhigh"',desc:x.t("modelPlugin.variables.reasoningEffort"),capabilities:["text"]},{name:"http",type:"object",desc:x.t("modelPlugin.variables.http")},{name:"request",type:"function",desc:x.t("modelPlugin.variables.request")},{name:"poll",type:"function",desc:x.t("modelPlugin.variables.poll")},{name:"sleep",type:"function",desc:x.t("modelPlugin.variables.sleep")},{name:"signal",type:"AbortSignal",desc:x.t("modelPlugin.variables.signal")},{name:"onDelta",type:"function",desc:x.t("modelPlugin.variables.onDelta"),capabilities:["text"]}]}function Do(e){return x.t(`modelPlugin.returns.${e}`)}function Oi(e,t,n=""){const r=jo().filter(i=>!i.capabilities||i.capabilities.includes(e)),s=[x.t("modelPlugin.authoring.intro",{capability:x.t(`config.channelEditor.capabilities.${e}`),model:t||x.t("modelPlugin.authoring.anyModel")}),"",x.t("modelPlugin.authoring.shape"),"",x.t("modelPlugin.authoring.returnTitle"),Do(e),"",x.t("modelPlugin.authoring.variablesTitle"),...r.map(i=>`- ${i.name} (${i.type}): ${i.desc}`),"",x.t("modelPlugin.authoring.rulesTitle"),x.t("modelPlugin.authoring.rules")],o=vo()[e];if(o.length){s.push("",x.t("modelPlugin.authoring.examplesTitle"));for(const i of o)s.push("",`${i.label}`,i.script)}return n.trim()&&s.push("",x.t("modelPlugin.authoring.draftTitle"),n.trim()),s.join(`
`)}function vo(){return{image:[{label:x.t("modelPlugin.templates.openai"),script:`/**
 * OpenAI image generation and editing.
 * Text-to-image uses POST /v1/images/generations (JSON) when images is empty.
 * Image editing uses POST /v1/images/edits (multipart) when images has data URLs.
 * @param {string} prompt
 * @param {string[]} images - reference images as data URLs; empty for text-to-image
 * @param {object} params
 * @param {string} params.size - output size, e.g. "1024x1024" or "auto"
 * @param {string} params.quality - "low" | "medium" | "high" | "xhigh" | "max"
 * @param {number} params.count - number of images
 * @param {string} [params.background] - "transparent" when requested
 * @param {string} model
 * @param {string} baseUrl
 * @param {string} apiKey
 * @param {function} request - raw HTTP helper; relative urls join baseUrl without /v1
 * @returns {Promise<string[]>} image URLs or data URLs
 */
async function generateImage({
  prompt,
  images,
  params: {
    size,
    quality,
    count,
    background,
  },
  model,
  baseUrl,
  apiKey,
  request,
}) {
  if (images.length === 0) {
    const data = await request({
      method: "post",
      url: \`\${baseUrl}/v1/images/generations\`,
      headers: {
        "Content-Type": "application/json",
        Authorization: \`Bearer \${apiKey}\`,
      },
      data: {
        model: model,
        prompt: prompt,
        n: count,
        size: size,
        quality: quality,
        background: background,
        response_format: "b64_json",
      },
    });
    const urls = [];
    for (const item of data.data || []) {
      urls.push(item.b64_json ? \`data:image/png;base64,\${item.b64_json}\` : item.url);
    }
    return urls;
  }

  const form = new FormData();
  form.set("model", model);
  form.set("prompt", prompt);
  form.set("n", String(count));
  form.set("size", size);
  form.set("quality", quality);
  form.set("background", background);
  form.set("response_format", "b64_json");
  const imageField = images.length > 1 ? "image[]" : "image";
  for (const dataUrl of images) {
    form.append(imageField, await (await fetch(dataUrl)).blob(), "ref.png");
  }
  const edited = await request({
    method: "post",
    url: \`\${baseUrl}/v1/images/edits\`,
    headers: {
      Authorization: \`Bearer \${apiKey}\`,
    },
    data: form,
  });
  const urls = [];
  for (const item of edited.data || []) {
    urls.push(item.b64_json ? \`data:image/png;base64,\${item.b64_json}\` : item.url);
  }
  return urls;
}

return await generateImage({
  prompt,
  images,
  params,
  model,
  baseUrl,
  apiKey,
  request,
});`},{label:x.t("modelPlugin.templates.gemini"),script:`/**
 * Gemini image generation via models/{model}:generateContent.
 * Reference images go into parts.inline_data. size maps to aspectRatio, resolution maps to imageSize; Gemini has no quality parameter.
 * @param {string} prompt
 * @param {string[]} images - reference images as data URLs
 * @param {object} params
 * @param {string} params.size - "2048x2048", "16:9", "auto", etc.; sent as aspectRatio
 * @param {string} params.resolution - "1k" | "2k" | "4k" | "auto"; sent as imageSize
 * @param {string} params.quality - "low" | "medium" | "high" | "xhigh" | "max"; unused here
 * @param {number} params.count - number of generateContent calls
 * @param {string} model
 * @param {string} baseUrl
 * @param {string} apiKey
 * @param {function} request
 * @returns {Promise<string[]>} image data URLs
 */
function gcd(a, b) {
  return b ? gcd(b, a % b) : a;
}

async function generateImage({
  prompt,
  images,
  params: {
    size,
    resolution,
    count,
  },
  model,
  baseUrl,
  apiKey,
  request,
}) {
  const parts = [{ text: prompt }];
  for (const dataUrl of images) {
    const match = dataUrl.match(/^data:([^;]+);base64,(.*)$/);
    if (match) {
      parts.push({
        inline_data: {
          mime_type: match[1],
          data: match[2],
        },
      });
    }
  }

  let aspectRatio = "1:1";
  if (size && size !== "auto") {
    const pixels = size.match(/^(\\d+)x(\\d+)$/);
    if (pixels) {
      const width = Number(pixels[1]);
      const height = Number(pixels[2]);
      const divisor = gcd(width, height);
      aspectRatio = \`\${width / divisor}:\${height / divisor}\`;
    } else if (size.includes(":")) {
      aspectRatio = size;
    }
  }
  const imageSize = resolution && resolution !== "auto" ? resolution.toUpperCase() : undefined;
  const n = Number(count) || 1;
  const urls = [];

  for (let i = 0; i < n; i++) {
    const data = await request({
      method: "post",
      url: \`\${baseUrl}/v1beta/models/\${model}:generateContent\`,
      headers: {
        "Content-Type": "application/json",
        "x-goog-api-key": apiKey,
      },
      data: {
        contents: [
          {
            role: "user",
            parts: parts,
          },
        ],
        generationConfig: {
          responseModalities: ["TEXT", "IMAGE"],
          imageConfig: {
            aspectRatio: aspectRatio,
            imageSize: imageSize,
          },
        },
      },
    });
    for (const candidate of data.candidates || []) {
      for (const part of candidate.content?.parts || []) {
        const img = part.inlineData || part.inline_data;
        if (img && img.data) {
          urls.push(\`data:\${img.mimeType || img.mime_type || "image/png"};base64,\${img.data}\`);
        }
      }
    }
  }
  return urls;
}

return await generateImage({
  prompt,
  images,
  params,
  model,
  baseUrl,
  apiKey,
  request,
});`}],video:[{label:x.t("modelPlugin.templates.openai"),script:`/**
 * OpenAI-compatible video: POST /v1/videos (multipart), then poll GET /v1/videos/{id}.
 * Do not set Content-Type on FormData; the browser adds the boundary.
 * @param {string} prompt
 * @param {string[]} images - reference images as data URLs
 * @param {File[]} videos - reference videos; empty when none
 * @param {File[]} audios - reference audio; empty when none
 * @param {object} params
 * @param {string} params.mode - "frames" uses first/last frame fields; "reference" sends all images as references. More than 2 images become "reference".
 * @param {string|number} params.seconds - duration
 * @param {string} params.size - output size, e.g. "1280x720"
 * @param {string} params.resolution - e.g. "720p"
 * @param {boolean} params.generateAudio
 * @param {boolean} params.watermark
 * @param {string} model
 * @param {string} baseUrl
 * @param {string} apiKey
 * @param {function} request
 * @param {function} poll
 * @returns {Promise<{url: string}|Blob>}
 */
async function generateVideo({
  prompt,
  images,
  videos,
  audios,
  params: {
    mode,
    seconds,
    size,
    resolution,
    generateAudio,
    watermark,
  },
  model,
  baseUrl,
  apiKey,
  request,
  poll,
}) {
  const form = new FormData();
  form.set("model", model);
  form.set("prompt", prompt);
  form.set("seconds", String(seconds || 8));
  form.set("size", String(size || "1280x720"));
  form.set("resolution_name", String(resolution || "720p"));
  form.set("generate_audio", String(generateAudio !== false));
  form.set("watermark", String(watermark === true));
  form.set("mode", mode);
  if (mode === "frames") {
    if (images[0]) {
      form.append("first_frame", await (await fetch(images[0])).blob(), "first.png");
    }
    if (images[1]) {
      form.append("last_frame", await (await fetch(images[1])).blob(), "last.png");
    }
  } else {
    for (const dataUrl of images) {
      form.append("image[]", await (await fetch(dataUrl)).blob(), "ref.png");
    }
  }
  for (const file of videos) {
    form.append("video[]", file);
  }
  for (const file of audios) {
    form.append("audio[]", file);
  }

  const headers = {
    Authorization: \`Bearer \${apiKey}\`,
  };
  const task = await request({
    method: "post",
    url: \`\${baseUrl}/v1/videos\`,
    headers,
    data: form,
  });

  return await poll(
    async () => {
      const state = await request({
        method: "get",
        url: \`\${baseUrl}/v1/videos/\${task.id}\`,
        headers,
      });
      if (state.status === "failed" || state.status === "cancelled") {
        throw new Error(state.error && state.error.message ? state.error.message : "video generation failed");
      }
      if (state.video_url || state.url) {
        return { url: state.video_url || state.url };
      }
      if (state.status === "completed") {
        return await request({
          method: "get",
          url: \`\${baseUrl}/v1/videos/\${task.id}/content\`,
          headers,
          responseType: "blob",
        });
      }
      return null;
    },
    (result) => result,
    { intervalMs: 2500, timeoutMs: 300000 },
  );
}

return await generateVideo({
  prompt,
  images,
  videos,
  audios,
  params,
  model,
  baseUrl,
  apiKey,
  request,
  poll,
});`},{label:x.t("modelPlugin.templates.gemini"),script:`/**
 * Gemini Veo video: POST models/{model}:predictLongRunning, then poll the operation.
 * First/last-frame mode: images[0] -> image, images[1] -> lastFrame.
 * Reference mode: all images -> referenceImages.
 * @param {string} prompt
 * @param {string[]} images - reference images as data URLs
 * @param {File[]} videos - reference videos; empty when none
 * @param {File[]} audios - reference audio; empty when none
 * @param {object} params
 * @param {string} params.mode - "frames" or "reference"
 * @param {string|number} params.seconds - sent as durationSeconds
 * @param {string} params.size - pixel size; mapped to aspectRatio when needed
 * @param {string} params.ratio - aspect ratio, e.g. "16:9"
 * @param {string} params.resolution - e.g. "720p"
 * @param {boolean} params.generateAudio
 * @param {boolean} params.watermark - sent as addWatermark
 * @param {string} model
 * @param {string} baseUrl
 * @param {string} apiKey
 * @param {function} request
 * @param {function} poll
 * @returns {Promise<{url: string}>}
 */
async function generateVideo({
  prompt,
  images,
  videos,
  audios,
  params: {
    mode,
    seconds,
    size,
    resolution,
    ratio,
    generateAudio,
    watermark,
  },
  model,
  baseUrl,
  apiKey,
  request,
  poll,
}) {
  async function toInline(source) {
    if (typeof source === "string") {
      const match = source.match(/^data:([^;]+);base64,(.*)$/);
      return {
        bytesBase64Encoded: match ? match[2] : "",
        mimeType: match ? match[1] : "image/png",
      };
    }
    const dataUrl = await new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result || ""));
      reader.onerror = () => reject(reader.error);
      reader.readAsDataURL(source);
    });
    const match = String(dataUrl).match(/^data:([^;]+);base64,(.*)$/);
    return {
      bytesBase64Encoded: match ? match[2] : "",
      mimeType: match ? match[1] : (source.type || "application/octet-stream"),
    };
  }

  const aspectRatioMap = {
    "1280x720": "16:9",
    "1920x1080": "16:9",
    "720x1280": "9:16",
    "1080x1920": "9:16",
  };
  let aspectRatio = ratio || size || "16:9";
  if (aspectRatio === "auto") {
    aspectRatio = "16:9";
  }
  if (aspectRatioMap[aspectRatio]) {
    aspectRatio = aspectRatioMap[aspectRatio];
  }

  const instance = {
    prompt: prompt,
  };
  if (mode === "frames") {
    if (images[0]) {
      instance.image = await toInline(images[0]);
    }
    if (images[1]) {
      instance.lastFrame = await toInline(images[1]);
    }
  } else {
    instance.referenceImages = [];
    for (const dataUrl of images) {
      instance.referenceImages.push({
        image: await toInline(dataUrl),
        referenceType: "asset",
      });
    }
  }
  if (videos[0]) {
    instance.video = await toInline(videos[0]);
  }
  if (audios[0]) {
    instance.audio = await toInline(audios[0]);
  }

  const headers = {
    "Content-Type": "application/json",
    "x-goog-api-key": apiKey,
  };
  const op = await request({
    method: "post",
    url: \`\${baseUrl}/v1beta/models/\${model}:predictLongRunning\`,
    headers,
    data: {
      instances: [instance],
      parameters: {
        aspectRatio: aspectRatio,
        durationSeconds: Number(seconds) || 8,
        resolution: resolution || "720p",
        generateAudio: generateAudio !== false,
        addWatermark: watermark === true,
      },
    },
  });

  return await poll(
    () => request({
      method: "get",
      url: \`\${baseUrl}/v1beta/\${op.name}\`,
      headers,
    }),
    (state) => {
      if (state.error) {
        throw new Error(state.error.message || "video generation failed");
      }
      if (!state.done) return null;
      const uri = state.response?.generateVideoResponse?.generatedSamples?.[0]?.video?.uri;
      if (!uri) throw new Error("Gemini did not return a video URI");
      if (uri.includes("key=")) return { url: uri };
      const separator = uri.includes("?") ? "&" : "?";
      return { url: uri + separator + "key=" + apiKey };
    },
    { intervalMs: 5000, timeoutMs: 300000 },
  );
}

return await generateVideo({
  prompt,
  images,
  videos,
  audios,
  params,
  model,
  baseUrl,
  apiKey,
  request,
  poll,
});`}],audio:[{label:x.t("modelPlugin.templates.openai"),script:`/**
 * OpenAI speech: POST /v1/audio/speech.
 * @param {string} prompt - text to speak
 * @param {object} params
 * @param {string} params.voice
 * @param {string} params.format - response_format, e.g. "mp3"
 * @param {string|number} params.speed
 * @param {string} [params.instructions] - voice style instructions
 * @param {string} model
 * @param {string} baseUrl
 * @param {string} apiKey
 * @param {function} request
 * @returns {Promise<Blob>}
 */
async function generateAudio({
  prompt,
  params: {
    voice,
    format,
    speed,
    instructions,
  },
  model,
  baseUrl,
  apiKey,
  request,
}) {
  return await request({
    method: "post",
    url: \`\${baseUrl}/v1/audio/speech\`,
    headers: {
      "Content-Type": "application/json",
      Authorization: \`Bearer \${apiKey}\`,
    },
    responseType: "blob",
    data: {
      model: model,
      input: prompt,
      voice: voice,
      response_format: format,
      speed: Number(speed),
      instructions: instructions,
    },
  });
}

return await generateAudio({
  prompt,
  params,
  model,
  baseUrl,
  apiKey,
  request,
});`},{label:x.t("modelPlugin.templates.gemini"),script:`/**
 * Gemini TTS: POST models/{model}:generateContent with AUDIO modality.
 * Audio bytes are returned in inlineData.data (base64 PCM).
 * @param {string} prompt - text to speak
 * @param {object} params
 * @param {string} params.voice - prebuilt voice name
 * @param {string} model
 * @param {string} baseUrl
 * @param {string} apiKey
 * @param {function} request
 * @returns {Promise<{data: string}>}
 */
async function generateAudio({
  prompt,
  params: {
    voice,
  },
  model,
  baseUrl,
  apiKey,
  request,
}) {
  const data = await request({
    method: "post",
    url: \`\${baseUrl}/v1beta/models/\${model}:generateContent\`,
    headers: {
      "Content-Type": "application/json",
      "x-goog-api-key": apiKey,
    },
    data: {
      contents: [
        {
          role: "user",
          parts: [{ text: prompt }],
        },
      ],
      generationConfig: {
        responseModalities: ["AUDIO"],
        speechConfig: {
          voiceConfig: {
            prebuiltVoiceConfig: {
              voiceName: voice,
            },
          },
        },
      },
    },
  });
  const parts = data.candidates?.[0]?.content?.parts || [];
  let audio = null;
  for (const part of parts) {
    audio = part.inlineData || part.inline_data;
    if (audio && audio.data) break;
  }
  if (!audio || !audio.data) throw new Error("Gemini did not return audio");
  return { data: audio.data };
}

return await generateAudio({
  prompt,
  params,
  model,
  baseUrl,
  apiKey,
  request,
});`}],text:[{label:x.t("modelPlugin.templates.openai"),script:`/**
 * OpenAI text: POST /v1/responses.
 * @param {{role: string, content: string}[]} messages - includes the system message when present
 * @param {string} model
 * @param {string} baseUrl
 * @param {string} apiKey
 * @param {string} reasoningEffort - "auto" | "low" | "medium" | "high" | "xhigh"; omit reasoning when "auto"
 * @param {function} request
 * @param {function} onDelta - push streaming text
 * @returns {Promise<string>}
 */
async function generateText({
  messages,
  model,
  baseUrl,
  apiKey,
  reasoningEffort,
  request,
  onDelta,
}) {
  const body = {
    model: model,
    input: messages,
  };
  if (reasoningEffort && reasoningEffort !== "auto") {
    body.reasoning = {
      effort: reasoningEffort,
    };
  }
  const data = await request({
    method: "post",
    url: \`\${baseUrl}/v1/responses\`,
    headers: {
      "Content-Type": "application/json",
      Authorization: \`Bearer \${apiKey}\`,
    },
    data: body,
  });
  const text = data.output_text
    || (data.output || []).flatMap((o) => o.content || []).map((c) => c.text || "").join("")
    || "";
  onDelta(text);
  return text;
}

return await generateText({
  messages,
  model,
  baseUrl,
  apiKey,
  reasoningEffort,
  request,
  onDelta,
});`},{label:x.t("modelPlugin.templates.gemini"),script:`/**
 * Gemini text: POST models/{model}:generateContent.
 * System messages are skipped in contents; systemPrompt goes to systemInstruction.
 * @param {{role: string, content: string}[]} messages
 * @param {string} systemPrompt
 * @param {string} model
 * @param {string} baseUrl
 * @param {string} apiKey
 * @param {function} request
 * @param {function} onDelta - push streaming text
 * @returns {Promise<string>}
 */
async function generateText({
  messages,
  systemPrompt,
  model,
  baseUrl,
  apiKey,
  request,
  onDelta,
}) {
  const contents = [];
  for (const message of messages) {
    if (message.role === "system") continue;
    contents.push({
      role: message.role === "assistant" ? "model" : "user",
      parts: [{ text: message.content }],
    });
  }
  const body = {
    contents: contents,
  };
  if (systemPrompt) {
    body.systemInstruction = {
      parts: [{ text: systemPrompt }],
    };
  }
  const data = await request({
    method: "post",
    url: \`\${baseUrl}/v1beta/models/\${model}:generateContent\`,
    headers: {
      "Content-Type": "application/json",
      "x-goog-api-key": apiKey,
    },
    data: body,
  });
  let text = "";
  for (const part of data.candidates?.[0]?.content?.parts || []) {
    text += part.text || "";
  }
  onDelta(text);
  return text;
}

return await generateText({
  messages,
  systemPrompt,
  model,
  baseUrl,
  apiKey,
  request,
  onDelta,
});`}]}}async function Fo(config, prompt, capability, references = [], options) {
    options?.signal?.throwIfAborted();
    // Revalidate the selected group/model before a paid submission.
    const displayed = capability === "video" ? studioVideoChoice(Ze(), config) : null;
    const refreshed = await lr();
    if (capability === "video") {
        const fresh = studioVideoChoice(refreshed, config);
        if (!displayed || !fresh || displayed.model !== fresh.model)
            throw new Error("视频选项已变化：模型不可用或已切换，请重新选择后生成。本次未提交。");
        for (const [field,label] of Object.entries({aspect_ratio:"比例",seconds:"时长",resolution:"分辨率",mode:"模式",size:"尺寸",fps:"帧率",generate_audio:"音频",watermark:"水印"})) {
            if (displayed[field] !== fresh[field])
                throw new Error("视频选项已变化："+label+"已变更，请确认参数后再生成。本次未提交。");
        }
    }
    return studioSubmitCountedJob(refreshed, config, prompt, capability, references, options);
}
function studioVideoChoice(groups, config) {
    const resolved = canvasResolveVideoConfig(groups, config, canvasFamilyPricing.getState().data);
    const profile = Yt(groups, resolved.model, "video");
    if (!profile) return null;
    return {model:resolved.model, ...Vn(resolved, profile, "video")};
}
async function studioSubmitCountedJob(groups, config, prompt, capability, references, options) {
    options?.signal?.throwIfAborted();
    if (capability === "video")
        config = canvasResolveVideoConfig(groups, config, canvasFamilyPricing.getState().data);
    const selection = Qt(groups, config.model, capability);
    if (!selection)
        throw new Error("所选分组或模型已不可用，请重新选择。");
    const profile = Yt(groups, config.model, capability) || {};
    const normalized = { ...config, ...Zt(config, profile, capability) };
    let parameters = Vn(capability === "image" ? { ...normalized, count: "1" } : normalized, profile, capability);
    // If n=1 is not advertised, use the route default instead of falling back to a native batch.
    if (capability === "image" && parameters.n !== 1)
        delete parameters.n;
    const draft = config.systemPrompt.trim() ? `${config.systemPrompt.trim()}\n\n${prompt}` : prompt;
    const midjourney = capability === "image" && Wn(selection.model.id);
    let text = capability === "video" ? appendStudioVideoAspectRatio(draft, normalized, profile) : midjourney && config.mjNoText ? appendMidjourneyNoText(draft) : draft;
    const videoLimit = capability === "video" ? videoPromptLimit(groups, config.model) : 0;
    if (videoLimit && Array.from(text).length > videoLimit)
        throw new Error(`提示词共 ${Array.from(text).length} 个字符，当前模型上限为 ${videoLimit}，请缩短后提交。`);
    if (midjourney) {
        const fullSeries = Jn(selection.model.id);
        // Match the deployed adapters' prompt and reference rules.
        const limit = fullSeries && !isStudioMidjourney2(selection.model.id) ? 32768 : 750;
        const maxReferences = isStudioMjVersioned(selection.model.id) || /^mj-/i.test(selection.model.id) ? 5 : 1;
        if (Array.from(text).length > limit)
            throw new Error(`Midjourney 提示词不能超过 ${limit} 个字符。`);
        if (references.length > maxReferences)
            throw new Error(`当前 Midjourney 模型最多接受 ${maxReferences} 张参考图。`);
    }
    if (capability === "image")
        ({ prompt: text, parameters } = prepareStudioMjRequest(selection.model.id, text, parameters));
    const referenceField = capability === "image" ? studioContractReferenceField(selection.model.id) : undefined;
    if (capability === "image" && (!references.length || referenceField)) {
        const images = await Promise.all(references.map(image => ar(image)));
        const reference = images.length === 1 ? { image: images[0] } : images.length && referenceField ? { [referenceField]: images } : {};
        return ze("/jobs/images/generations", JSON.stringify({ model: selection.model.id, prompt: text, ...parameters, ...reference }), selection.group.id, options, "application/json");
    }
    const files = await Promise.all(references.map(async (image) => dr({ ...image, dataUrl: await ar(image) })));
    const body = new FormData();
    body.set("model", selection.model.id);
    body.set("prompt", text);
    Object.entries(parameters).forEach(([name, value]) => body.set(name, String(value)));
    if (capability === "video") {
        const videos = options?.referenceVideos ?? [], audios = options?.referenceAudios ?? [];
        const total = files.length + videos.length + audios.length;
        const upload = profile.reference_upload;
        if (normalized.videoMode === "text" && total)
            throw new Error("文生视频模式不能携带参考素材。");
        if (upload) {
            const frames = Gn(normalized, profile);
            if (frames && (files.length !== 2 || videos.length || audios.length))
                throw new Error("首尾帧模式只接受两张图片，依次作为首帧和尾帧。");
            for (const [kind, entries, limit] of [["image", files, upload.images], ["video", videos, upload.videos], ["audio", audios, upload.audios]]) {
                if (entries.length > limit || entries.some(file => !file.size || file.size > upload.max_file_bytes || !file.type.startsWith(`${kind}/`))) {
                    throw new Error("参考素材超出当前模型支持的数量、类型或文件大小。");
                }
            }
            if (total > upload.max_files)
                throw new Error("参考素材总数超出当前模型上限。");
            body.set("studio_video_upload", upload.protocol);
            files.forEach((file, i) => body.append(frames ? i ? "end_frame" : "first_frame" : "input_reference", file));
            videos.forEach(file => body.append("reference_video", file));
            audios.forEach(file => body.append("reference_audio", file));
            return ze("/jobs/videos", body, selection.group.id, options);
        }
        if (videos.length || audios.length)
            throw new Error("所选模型没有开放参考视频或音频。");
    }
    files.forEach((file) => body.append(midjourney ? (files.length === 1 ? "image" : "image[]") : "input_reference", file));
    return ze(capability === "video" ? "/jobs/videos" : "/jobs/images/edits", body, selection.group.id, options);
}async function Dn(config, prompt, references = [], options) {
    if (Wn(config.model)) {
        const job = await Fo(config, prompt, "image", references, options);
        return pr(job.id, options);
    }
    const target = parseStudioImageCount(config.count);
    if (!target)
        throw new Error(`生成张数必须是 1–${studioImageCountLimit} 之间的整数。`);
    options?.signal?.throwIfAborted();
    const groups = await lr();
    const images = [];
    for (let offset = 0; offset < target; offset++) {
        options?.signal?.throwIfAborted();
        options?.onImageBatchStart?.(offset);
        const job = await studioSubmitCountedJob(groups, config, prompt, "image", references, options);
        const result = await pr(job.id, options);
        images.push(...result);
        const expected = result.length === 1;
        await options?.onImageBatchResult?.(result, offset, expected && offset + 1 === target);
        if (!expected && (options?.onImageBatchResult || target > 1)) {
            throw new Error(`接口本批返回 ${result.length} 张，预期 1 张；已保留返回的图片，其余批次未提交。`);
        }
    }
    return images;
}const C=(e,t)=>x.t(`apiErrors.${e}`,t);function te(e){if(!e)return"";if(typeof e=="string")try{const r=JSON.parse(e),s=te(r)||e;return s===e&&typeof r=="object"&&Object.keys(r).length===0?"":s}catch{return/<[a-z][\s\S]*>/i.test(e)?C("htmlError",{preview:`${e.slice(0,80)}...`}):e}if(typeof e!="object")return"";const t=e,n=typeof t.error=="string"?t.error:t.error?.message;return te(t.msg)||te(t.message)||te(n)||te(t.detail)||""}function rt(e,t){if(A.isCancel(e))return C("requestCanceled");if(A.isAxiosError(e)){if(e.code==="ECONNABORTED"||e.code==="ETIMEDOUT")return C("imageTimeout");if(!e.response&&e.code==="ERR_NETWORK")return C("requestFailed");const n=e.response?.data,r=te(n);if(r)return r;const s=De(e.response?.status,t);return s||e.message||t}return e instanceof DOMException&&e.name==="AbortError"?C("requestCanceled"):e instanceof Error?te(e.message)||e.message:t}function De(e,t){return e===401||e===403?C("authenticationFailed"):e===429?C("rateLimited"):e===404?C("notFound"):e===502?C("badGateway"):e===503?C("serviceBusy"):e?C("httpFailed",{status:e}):t}function Lo(e,t){return st(e.baseUrl,t)}function ko(e,t){return{Authorization:`Bearer ${e.apiKey}`,...ur(e.studioGroup),"Content-Type":t}}function qo(e){const t=e.baseUrl.trim().replace(/\/+$/,""),n=t.toLowerCase();return n.endsWith("/v1")||n.endsWith("/v1beta")?t:`${t}/v1beta`}function Bo(e){return e.trim().replace(/^models\//,"")}function vn(e,t){const n=qo(e);return t?Qe(`${n}/models/${encodeURIComponent(Bo(e.model))}:${t}`):Qe(`${n}/models`)}function Fn(e){return{"x-goog-api-key":e.apiKey,"Content-Type":"application/json"}}function $t(e,t){const n=e.systemPrompt.trim();return n?[{role:"system",content:n},...t]:t}function Mo(e){return e.flatMap(t=>"type"in t?[t]:t.role==="tool"?[{type:"function_call_output",call_id:t.tool_call_id,output:t.content}]:[{role:t.role,content:Io(t.content||"")}])}function Io(e){return Array.isArray(e)?e.map(t=>t.type==="text"?{type:"input_text",text:t.text}:{type:"input_image",image_url:t.image_url.url}):String(e||"")}function zt(e){const t=e.output||[],n=e.output_text||t.flatMap(s=>s.type==="message"?s.content||[]:[]).map(s=>s.text||"").join(""),r=t.filter(s=>s.type==="function_call").map(s=>({id:s.call_id||s.id||"",type:"function",function:{name:s.name||"",arguments:s.arguments||"{}"}})).filter(s=>s.id&&s.function.name);return{content:n,toolCalls:r}}function ce(e){return!!(e&&typeof e=="object"&&!Array.isArray(e))}function Ln(e){if(!ce(e))return"";const t=ce(e.error)?e.error:void 0,n=ce(e.response)?e.response:void 0,r=n&&ce(n.error)?n.error:void 0;return ve(e.msg)||ve(t?.message)||ve(r?.message)}function ve(e){return typeof e=="string"?e:""}function Ht(e){if(typeof e.code=="number"&&e.code!==0)throw new Error(e.msg||C("requestFailed"));if(e.error?.message)throw new Error(e.error.message)}function kn(e){if(e.error?.message)throw new Error(e.error.message);if(e.promptFeedback?.blockReason)throw new Error(C("geminiRejected",{reason:e.promptFeedback.blockReason}))}async function qn(e,t){const n=await e.text();if(!n)return De(e.status,t);try{return Ln(JSON.parse(n))||De(e.status,t)}catch{return n.slice(0,300)||De(e.status,t)}}function Kt(e,t,n){const r=e.split(/\r?\n/).filter(a=>a.startsWith("data:")).map(a=>a.slice(5).replace(/^ /,"")).join(`
`).trim();if(!r||r==="[DONE]")return;const s=JSON.parse(r),o=ve(s.type),i=Ln(s);i&&(t.error=i),o==="response.output_text.delta"&&typeof s.delta=="string"&&(t.text+=s.delta,n?.(t.text)),o==="response.output_text.done"&&!t.text&&typeof s.text=="string"&&(t.text=s.text,n?.(t.text)),o==="response.completed"&&ce(s.response)?t.payload=s.response:Array.isArray(s.output)&&(t.payload=s)}function Vt(e,t,n,r=!1){for(e.buffer+=t;;){const s=e.buffer.match(/\r?\n\r?\n/);if(!s)break;const o=s.index??0;Kt(e.buffer.slice(0,o),e,n),e.buffer=e.buffer.slice(o+s[0].length)}r&&e.buffer.trim()&&(Kt(e.buffer,e,n),e.buffer="")}async function $o(e,t,n,r){const s=await fetch(Lo(e,"/responses"),{method:"POST",headers:{...ko(e,"application/json"),Accept:"text/event-stream"},body:JSON.stringify({...t,stream:!0}),signal:r?.signal});if(!s.ok)throw new Error(await qn(s,C("requestFailed")));if(!s.body){const f=await s.json();return Ht(f),zt(f)}const o=s.body.getReader(),i=new TextDecoder,a={buffer:"",text:""};for(;;){const{done:f,value:d}=await o.read();if(f)break;if(Vt(a,i.decode(d,{stream:!0}),n),a.error)throw new Error(a.error)}if(Vt(a,i.decode(),n,!0),a.error)throw new Error(a.error);if(!a.payload)return{content:a.text,toolCalls:[]};Ht(a.payload);const c=zt(a.payload);return{...c,content:a.text||c.content}}function zo(e,t,n){const r=[e.systemPrompt.trim(),...t.flatMap(o=>!("type"in o)&&o.role==="system"?[Wo(o.content)]:[])].filter(Boolean).join(`

`);return{contents:Ho(t.filter(o=>"type"in o?!0:o.role!=="system")),...r?{systemInstruction:{parts:[{text:r}]}}:{},...n}}function Ho(e){const t=new Map;return e.flatMap(n=>{if("type"in n)return t.set(n.call_id,n.name),[{role:"model",parts:[{functionCall:{id:n.call_id,name:n.name,args:Jo(n.arguments)},...n.thoughtSignature?{thoughtSignature:n.thoughtSignature}:{}}]}];if(n.role==="tool"){const r=t.get(n.tool_call_id)||"tool_result";return[{role:"user",parts:[{functionResponse:{id:n.tool_call_id,name:r,response:{result:Bn(n.content)}}}]}]}return[{role:n.role==="assistant"?"model":"user",parts:Ko(n.content)}]})}function Ko(e){return Array.isArray(e)?e.map(t=>t.type==="text"?{text:t.text}:Vo(t.image_url.url)):[{text:String(e||"")}]}function Vo(e){const t=e.match(/^data:([^;,]+);base64,(.+)$/);return t?{inlineData:{mimeType:t[1],data:t[2]}}:{fileData:{fileUri:e,mimeType:"image/png"}}}function Wo(e){return Array.isArray(e)?e.map(t=>t.type==="text"?t.text:t.image_url.url).join(`
`):String(e||"")}function Jo(e){const t=Bn(e);return ce(t)?t:{}}function Bn(e){try{return JSON.parse(e)}catch{return e}}async function Go(e,t,n,r){const s=await fetch(`${vn(e,"streamGenerateContent")}?alt=sse`,{method:"POST",headers:Fn(e),body:JSON.stringify(t),signal:r?.signal});if(!s.ok)throw new Error(await qn(s,C("requestFailed")));if(!s.body){const c=await s.json();return Mn(c)}const o=s.body.getReader(),i=new TextDecoder,a={buffer:"",text:"",toolCalls:[]};for(;;){const{done:c,value:f}=await o.read();if(c)break;if(Wt(a,i.decode(f,{stream:!0}),n),a.error)throw new Error(a.error)}if(Wt(a,i.decode(),n,!0),a.error)throw new Error(a.error);return{content:a.text,toolCalls:a.toolCalls}}function Wt(e,t,n,r=!1){for(e.buffer+=t;;){const s=e.buffer.match(/\r?\n\r?\n/);if(!s)break;const o=s.index??0;Jt(e.buffer.slice(0,o),e,n),e.buffer=e.buffer.slice(o+s[0].length)}r&&e.buffer.trim()&&(Jt(e.buffer,e,n),e.buffer="")}function Jt(e,t,n){const r=e.split(/\r?\n/).filter(o=>o.startsWith("data:")).map(o=>o.slice(5).replace(/^ /,"")).join(`
`).trim();if(!r||r==="[DONE]")return;const s=Mn(JSON.parse(r));s.content&&(t.text+=s.content,n?.(t.text)),t.toolCalls.push(...s.toolCalls)}function Mn(e){kn(e);const t=e.candidates?.flatMap(s=>s.content?.parts||[])||[],n=t.map(s=>s.text||"").join(""),r=t.map(s=>s.functionCall).filter(s=>!!s?.name).map(s=>{const o=t.find(a=>a.functionCall===s),i=o?.thoughtSignature||o?.thought_signature;return{id:s.id||Yn(),type:"function",function:{name:s.name||"",arguments:JSON.stringify(s.args||{})},...i?{thoughtSignature:i}:{}}});return{content:n,toolCalls:r}}async function Pi(e,t,n){return Dn(e,t,[],n)}async function _i(e,t,n,r){return Dn(e,sr(t,n),n,r)}async function Ai(e,t,n,r){await cr();const s=Qn(e,e.model||e.textModel),o=Zn(e,e.model||e.textModel);if(o)try{const i=await No({capability:"text",script:o,config:s,messages:$t(s,t),signal:r?.signal,onDelta:n}),a=String(i??"").trim()||C("noContent");return a===C("noContent")&&n(a),a}catch(i){throw new Error(rt(i,C("requestFailed")))}try{if(s.apiFormat==="gemini"){const a=(await Go(s,zo(s,t),n,r)).content||C("noContent");return a===C("noContent")&&n(a),a}const i=(await $o(s,{model:s.model,input:Mo($t(s,t)),...s.reasoningEffort==="auto"?{}:{reasoning:{effort:s.reasoningEffort}}},n,r)).content||C("noContent");return i===C("noContent")&&n(i),i}catch(i){throw new Error(rt(i,C("requestFailed")))}}async function Xo(e){try{if(e.apiFormat==="gemini"){const n=await A.get(vn({...Gt,...e}),{headers:Fn({...Gt,...e})});return kn(n.data),(n.data.models||[]).map(r=>r.name?.replace(/^models\//,"")).filter(r=>!!r).sort((r,s)=>r.localeCompare(s))}return((await A.get(st(e.baseUrl,"/models"),{headers:{Authorization:`Bearer ${e.apiKey}`}})).data.data||[]).map(n=>n.id).filter(n=>!!n).sort((n,r)=>n.localeCompare(r))}catch(t){throw new Error(rt(t,C("modelReadFailed")))}}async function Ti(e){return Xo({baseUrl:e.baseUrl,apiKey:e.apiKey,apiFormat:e.apiFormat})}const Gt={baseUrl:"https://generativelanguage.googleapis.com",apiKey:"",apiFormat:"gemini",model:"",systemPrompt:""};export{ri as M,_i as a,Pi as b,Fo as c,A as d,No as e,vo as f,jo as g,Do as h,Oi as i,Ti as j,Ai as r};
