import { blankProfile, methods, type Profile, type Protocol } from "@/lib/exit-profiles"
import { Badge } from "./ui/badge"
import { Input } from "./ui/input"

const selectClass = "h-8 w-full min-w-0 rounded-lg border border-input bg-background px-2 text-sm"
const protocols: Protocol[] = ["Shadowsocks", "Vless"]

export function ProfileLinkField({raw,setRaw}:{raw:string;setRaw:(value:string)=>void}) {
  return <>
    <label className="grid min-w-0 gap-2 font-medium">
      单个节点链接
      <Input type="password" autoComplete="new-password" value={raw} maxLength={8192}
        placeholder="ss:// 或 vless://" onChange={e => setRaw(e.target.value)} />
    </label>
    <p className="text-xs leading-5 text-muted-foreground">仅在本页解析，不访问订阅网址。Vless 仅支持 REALITY + Vision。</p>
  </>
}

export function ProfileFields({draft,setDraft,allowProtocolChange,editing,requireName=false}:{
  draft:Profile;setDraft:(p:Profile)=>void;allowProtocolChange:boolean;editing:boolean;requireName?:boolean
}) {
  function field(label: string, value: string, change: (value: string) => void, placeholder = "", secret = false, required = false) {
    return (
      <label className="grid min-w-0 gap-1.5 font-medium">
        {label}
        <Input required={required} value={value} className="font-normal" placeholder={secret && editing ? "留空沿用原值" : placeholder} spellCheck={false}
          type={secret ? "password" : "text"} autoComplete={secret ? "new-password" : "off"}
          onChange={e => change(e.target.value)} />
      </label>
    )
  }
  return <>
    <div className="grid grid-cols-2 gap-3">
      <label className="grid min-w-0 gap-1.5 font-medium">协议类型
        <select className={selectClass} value={draft.protocol} disabled={!allowProtocolChange} onChange={e => {
          const base = blankProfile({host:draft.host,port:Number(draft.port)}, e.target.value as Protocol)
          setDraft({ ...base, name: draft.name, host: draft.host, port: draft.port })
        }}>
          {protocols.map(p => <option key={p}>{p}</option>)}
        </select>
      </label>
      {field(requireName?"节点名称":"名称（可选）", draft.name, name => setDraft({ ...draft, name }), "区分不同配置", false, requireName)}
    </div>
    <div className="grid grid-cols-[minmax(0,1fr)_6rem] gap-3">
      {field("服务地址", draft.host, host => setDraft({ ...draft, host }))}
      {field("服务端口", draft.port, port => setDraft({ ...draft, port }))}
    </div>
    {draft.protocol === "Shadowsocks" ? <>
      <label className="grid gap-1.5 font-medium">加密方式
        <select className={selectClass} value={draft.method} onChange={e => setDraft({ ...draft, method: e.target.value })}>
          {methods.map(m => <option key={m}>{m}</option>)}
        </select>
      </label>
      {field("密码", draft.password, password => setDraft({ ...draft, password }),
        draft.method.startsWith("2022-") ? "Base64 密钥" : "输入密码", true)}
    </> : <>
      <div className="flex flex-wrap gap-2"><Badge variant="secondary">REALITY</Badge><Badge variant="outline">xtls-rprx-vision</Badge></div>
      {field("UUID", draft.uuid, uuid => setDraft({ ...draft, uuid }), "输入 UUID", true)}
      {field("REALITY 公钥", draft.publicKey, publicKey => setDraft({ ...draft, publicKey }), "Base64URL 公钥")}
      {field("SNI", draft.sni, sni => setDraft({ ...draft, sni }), "edge.example")}
      <div className="grid grid-cols-2 gap-3">
        {field("Short ID（可选）", draft.shortId, shortId => setDraft({ ...draft, shortId }))}
        {field("指纹（可选）", draft.fingerprint, fingerprint => setDraft({ ...draft, fingerprint }), "chrome")}
      </div>
      {field("SpiderX（可选）", draft.spiderX, spiderX => setDraft({ ...draft, spiderX }))}
    </>}
  </>
}
