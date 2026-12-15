import { useEffect, useState, type ReactNode } from "react"
import { Link } from "react-router-dom"
import {
  ArrowDownIcon, ArrowUpIcon, CopyIcon, DownloadIcon, EllipsisIcon,
  PencilIcon, PlusIcon, PowerIcon, Trash2Icon,
} from "lucide-react"
import { toast } from "sonner"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Drawer, DrawerContent, DrawerDescription, DrawerFooter, DrawerHeader, DrawerTitle } from "@/components/ui/drawer"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useIsMobile } from "@/hooks/use-mobile"
import { api, newId } from "@/lib/network"
import {
  builtins, entries, freshItem, includedPolicies, includedRules, matchTypes, named,
  referencedBy, requiredPolicies, ruleName, targetName, validateRow,
  type Choice, type ClashView, type Endpoint, type Library, type Row, type Section, type Subscription,
} from "@/lib/subscriptions"

const pages = {
  subscriptions:{title:"Clash 订阅",item:"订阅",columns:["订阅名称","配置模板","节点","策略组","规则","兜底策略"],note:"将链接导入 Clash、Mihomo 或 Clash Claw。客户端刷新时会获取最新配置。"},
  rules:{title:"分流规则",item:"规则",columns:["顺序","匹配类型","匹配内容","目标策略","状态"],note:"从上往下匹配，命中后停止。每份订阅的兜底策略始终放在最后。"},
  policies:{title:"策略组",item:"策略",columns:["策略名称","类型","成员范围","检测地址","检测周期"],note:"策略组只使用当前订阅选中的转发，可在规则和兜底策略中引用。"},
  sets:{title:"规则集",item:"规则集",columns:["规则集名称","来源","行为","格式","条目 / 地址","更新周期"],note:"在规则管理中选择 RULE-SET 引用。仅导出订阅实际用到的规则集。"},
  templates:{title:"配置模板",item:"模板",columns:["模板名称","关联订阅"],note:"直接填写 Clash YAML 开头，例如端口、DNS 和 TUN。导出时会拼接节点、策略组、规则集和规则。"},
}
const policyTypes = {select:"手动选择", "url-test":"自动测速", fallback:"故障转移"}
const selectClass="h-9 min-w-0 w-full rounded-lg border border-input bg-background px-2.5 text-sm font-normal focus-visible:ring-2 focus-visible:ring-ring/50"
const fieldClass="flex min-w-0 flex-col gap-1.5 text-sm font-medium"
const noteClass="text-sm font-normal text-muted-foreground"
const names=(rows:Choice[])=> rows.map(r=>[r.id,r.name] as const)
const options=(items:readonly string[])=> items.map(v=>[v,v] as const)

function Field({label,children}:{label:string;children:ReactNode}) {
  return <label className={fieldClass}><span>{label}</span>{children}</label>
}
function Select<T extends string>({label,value,items,onChange}:{
  label:string; value:T; items:readonly (readonly [string,string])[]; onChange:(v:T)=>void
}) {
  return <Field label={label}><select required className={selectClass} value={value}
    onChange={e=>onChange(e.target.value as T)}>
    {!items.some(([id])=>id===value) && <option value="">请选择</option>}
    {items.map(([id,name])=><option key={id} value={id}>{name}</option>)}
  </select></Field>
}
function Checkbox({label,checked,onChange}:{label:string;checked:boolean;onChange:(v:boolean)=>void}) {
  return <label className="flex cursor-pointer items-center gap-2 text-sm"><input type="checkbox" checked={checked} className="size-4 accent-teal-600" onChange={e=>onChange(e.target.checked)}/>{label}</label>
}
function Checks({title,items,selected,required,onChange,empty}:{
  title:string; items:Choice[]; selected:string[]; required?:Set<string>; onChange:(ids:string[])=>void; empty?:ReactNode
}) {
  const union=new Set([...selected,...(required??[])])
  const removable=items.filter(x=>!required?.has(x.id))
  const all=removable.every(x=>selected.includes(x.id))
  return <fieldset className="min-w-0">
    <legend className="mb-2 flex w-full items-center justify-between gap-2 text-sm font-medium">
      <span>{title} <span className="ml-1 text-xs font-normal text-muted-foreground">{items.filter(x=>union.has(x.id)).length} / {items.length}</span></span>
      {removable.length>0 && <button type="button" className="cursor-pointer text-xs font-medium text-teal-700 hover:underline dark:text-teal-300" onClick={()=>onChange(all ? [] : removable.map(x=>x.id))}>{all?"清空":"全选"}</button>}
    </legend>
    <div className="max-h-52 divide-y overflow-y-auto rounded-lg border">
      {items.map(x=><label key={x.id} className="flex min-h-10 cursor-pointer items-center gap-2 px-3 py-2 hover:bg-muted/60">
        <input className="size-4 shrink-0 accent-teal-600" type="checkbox" checked={union.has(x.id)}
          disabled={required?.has(x.id)} onChange={e=>onChange(e.target.checked?[...selected,x.id]:selected.filter(id=>id!==x.id))}/>
        <span className="min-w-0 grow wrap-anywhere">{x.name}</span>
        {(x.detail||required?.has(x.id)) && <span className="shrink-0 text-xs text-muted-foreground">{required?.has(x.id)?"规则引用":x.detail}</span>}
      </label>)}
      {!items.length && <div className="p-3 text-sm text-muted-foreground">{empty||"暂无可选项"}</div>}
    </div>
  </fieldset>
}

function RulesEditor({db,row,set}:{db:Library;row:Library["rules"][number];set:(v:Row)=>void}) {
  const hints:Record<string,string>={"IP-CIDR":"192.168.0.0/16","IP-CIDR6":"fd00::/8",GEOIP:"CN",GEOSITE:"cn","DOMAIN-KEYWORD":"github"}
  return <>
    <Select label="匹配类型" value={row.match} items={options(matchTypes)} onChange={match=>set({...row,match,value:match==="RULE-SET"?db.sets[0]?.id??"":""})}/>
    {row.match==="RULE-SET" ? <>
      <Select label="规则集" value={row.value} items={names(db.sets)} onChange={value=>set({...row,value})}/>
      {!db.sets.length && <Link className="text-sm underline" to="/subscriptions/sets">先创建规则集</Link>}
    </> : <Field label="匹配内容"><Input required value={row.value} placeholder={hints[row.match]??"example.com"}
      onChange={e=>set({...row,value:e.target.value})}/></Field>}
    <Select label="目标策略" value={row.target} items={names([...builtins,...db.policies])} onChange={target=>set({...row,target})}/>
    <Checkbox label="启用规则" checked={row.enabled} onChange={enabled=>set({...row,enabled})}/>
  </>
}

function EditorFields({row,db,nodes,set}:{row:Row;db:Library;nodes:Endpoint[];set:(v:Row)=>void}) {
  if (row.kind==="rules") return <RulesEditor row={row} db={db} set={set}/>
  const title=pages[row.kind].item+"名称"
  return <>
    <Field label={title}><Input required maxLength={100} value={row.name} placeholder={"输入"+title} onChange={e=>set({...row,name:e.target.value})}/></Field>
    {row.kind==="subscriptions" && <>
      <Select label="配置模板" value={row.template} items={names(db.templates)} onChange={template=>set({...row,template})}/>
      {!db.templates.length && <Link className="underline" to="/subscriptions/templates">先创建配置模板</Link>}
      <Checks title="转发节点" items={nodes} selected={row.nodes} onChange={ids=>set({...row,nodes:ids})}
        empty={<Link className="underline" to="/forwards">先创建并启用转发</Link>}/>
      <Checks title="分流规则" items={db.rules.map(r=>({id:r.id,name:ruleName(db,r),detail:r.enabled?targetName(db,r.target):"已停用"}))}
        selected={row.rules} onChange={rules=>set({...row,rules})}/>
      <Select label="兜底策略 · MATCH" value={row.fallback} items={names([...builtins,...db.policies])} onChange={fallback=>set({...row,fallback})}/>
      <Checks title="策略组" items={db.policies.map(g=>({...g,detail:policyTypes[g.type]}))}
        selected={row.policies} required={requiredPolicies(db,row)} onChange={policies=>set({...row,policies})}/>
      <p className={noteClass}>规则和兜底策略引用的组会自动加入。移动规则顺序请到「规则管理」。</p>
    </>}
    {row.kind==="policies" && <>
      <Select label="策略类型" value={row.type} items={Object.entries(policyTypes).map(([k,v])=>[k,v+" · "+k] as const)} onChange={type=>set({...row,type})}/>
      <Checkbox label="使用订阅中的全部转发" checked={row.all} onChange={all=>set({...row,all})}/>
      {!row.all && <Checks title="指定成员" items={nodes} selected={row.nodes} onChange={ids=>set({...row,nodes:ids})}/>}
      {row.type!=="select" && <>
        <Field label="测试地址"><Input type="url" required value={row.url} onChange={e=>set({...row,url:e.target.value})}/></Field>
        <Field label="检测周期（秒）"><Input type="number" min="1" required value={row.interval||""} onChange={e=>set({...row,interval:Number(e.target.value)})}/></Field>
      </>}
    </>}
    {row.kind==="sets" && <>
      <div className="grid grid-cols-2 gap-3">
        <Select label="来源" value={row.source} items={[["inline","内联"],["http","远程 URL"]]} onChange={source=>set({...row,source})}/>
        <Select label="行为" value={row.behavior} items={options(["domain","ipcidr","classical"])} onChange={behavior=>set({...row,behavior,format:behavior==="classical"&&row.format==="mrs"?"yaml":row.format})}/>
      </div>
      {row.source==="inline" ?
        <Field label="内容 · 每行一条，不带策略"><textarea className="min-h-44 rounded-lg border p-3 font-mono text-sm font-normal" rows={8} required value={row.payload}
          placeholder={{domain:"+.example.com",ipcidr:"192.168.0.0/16",classical:"DOMAIN-SUFFIX,example.com"}[row.behavior]} onChange={e=>set({...row,payload:e.target.value})}/></Field> :
        <>
          <Field label="规则集地址"><Input type="url" required value={row.url} placeholder="https://example.com/rules.yaml" onChange={e=>set({...row,url:e.target.value})}/></Field>
          <Select label="格式" value={row.format} items={options(row.behavior==="classical"?["yaml","text"]:["yaml","text","mrs"])} onChange={format=>set({...row,format})}/>
          <Field label="更新周期（秒）"><Input type="number" required min="1" value={row.interval||""} onChange={e=>set({...row,interval:Number(e.target.value)})}/></Field>
          <p className={noteClass}>预览不会请求这个地址。配置将交给客户端更新，请使用公开的规则集链接。</p>
        </>}
    </>}
    {row.kind==="templates" &&
      <Field label="YAML 开头"><textarea
        className="min-h-80 w-full resize-y overflow-x-auto rounded-lg border border-input bg-background p-3 font-mono text-[13px]/6 font-normal focus-visible:ring-2 focus-visible:ring-ring/50"
        rows={15} wrap="off" spellCheck={false} autoCapitalize="off" autoCorrect="off"
        value={row.header} onChange={e=>set({...row,header:e.target.value})}/></Field>}
  </>
}

function rowCells(row:Row,db:Library) {
  switch (row.kind) {
    case "subscriptions":return [row.name,named(db.templates,row.template),row.nodes.length,includedPolicies(db,row).length,includedRules(db,row).length+" + MATCH",targetName(db,row.fallback)]
    case "rules":return [<Badge variant="secondary">{row.match}</Badge>,row.match==="RULE-SET"?named(db.sets,row.value):row.value,targetName(db,row.target),<span className={row.enabled?"text-teal-700 dark:text-teal-300":"text-muted-foreground"}>{row.enabled?"已启用":"已停用"}</span>]
    case "policies":return [row.name,policyTypes[row.type]+" · "+row.type,row.all?"订阅全部节点":row.nodes.length+" 个节点",row.type==="select"?"—":row.url,row.type==="select"?"—":row.interval+" 秒"]
    case "sets":return [row.name,row.source==="inline"?"内联":"远程",row.behavior,row.source==="inline"?"—":row.format,row.source==="inline"?entries(row).length+" 条":row.url,row.source==="inline"?"—":row.interval+" 秒"]
    case "templates":return [row.name,db.subscriptions.filter(s=>s.template===row.id).length+" 份"]
  }
}

function applyItem(db:Library,item:Row):Library {
  const rows:Row[]=db[item.kind]
  return {...db,[item.kind]:rows.some(r=>r.id===item.id)?rows.map(r=>r.id===item.id?item:r):[...rows,item]}
}
function removeMissing(row:Row,nodes:Endpoint[]):Row {
  if (row.kind!=="subscriptions" && row.kind!=="policies") return row
  return {...row,nodes:row.nodes.filter(id=>nodes.some(n=>n.id===id))}
}

export default function SubscriptionsPage({section}:{section:Section}) {
  const mobile=useIsMobile()
  const [view,setView]=useState<ClashView|null>(null)
  const [loadError,setLoadError]=useState("")
  const [retry,setRetry]=useState(0)
  const [draft,setDraft]=useState<Row|null>(null)
  const [error,setError]=useState("")
  const [saving,setSaving]=useState(false)
  const [linkOpen,setLinkOpen]=useState("")
  useEffect(()=>{
    let active=true
    void api<ClashView>("clash").then(v=>{if(active)setView(v)}).catch(e=>{if(active)setLoadError(e.message)})
    return ()=>{active=false}
  },[retry])
  if(!view) return <div className="space-y-3 p-4">
    <p>{loadError||"正在读取订阅配置…"}</p>
    {loadError&&<Button variant="outline" onClick={()=>{setLoadError("");setRetry(retry+1)}}>重试</Button>}
  </div>
  const {library:db,nodes,links,revision}=view
  const page=pages[section]
  const rows:Row[]=db[section]
  const editing=rows.some(r=>r.id===draft?.id)
  function change(row:Row|null) { setDraft(row); setError("") }
  async function update(next:Library) {
    const result=await api<ClashView>("clash","PUT",{library:next,revision})
    setView(result)
  }
  async function save(row:Row) {
    const normalized=row.kind==="rules"?{...row,value:row.value.trim()}:{...row,name:row.name.trim()}
    const issue=validateRow(db,normalized,nodes)
    if(issue) return setError(issue)
    setSaving(true)
    try {
      await update(applyItem(db,normalized))
      change(null)
      toast.success("已保存"+pages[row.kind].item)
    } catch(e) { setError(e instanceof Error?e.message:"保存失败") }
    finally { setSaving(false) }
  }
  async function persistEdit(next:Library,msg?:string) {
    setSaving(true)
    try { await update(next); if(msg) toast.success(msg) }
    catch(e) { toast.error(e instanceof Error?e.message:"保存失败") }
    finally { setSaving(false) }
  }
  async function remove(row:Row) {
    const ref=referencedBy(db,row)
    if(ref) return toast.error("「"+ref+"」正在使用，请先取消引用")
    if (!window.confirm("删除"+(row.kind==="rules"?ruleName(db,row):row.name)+"？")) return
    await persistEdit({...db,[section]:rows.filter(r=>r.id!==row.id)},"已删除")
  }
  function move(i:number,step:number) {
    const rules=[...db.rules]
    const [r]=rules.splice(i,1)
    rules.splice(i+step,0,r)
    void persistEdit({...db,rules})
  }
  async function linkAction(sub:Subscription,mode:"copy"|"download"|"rotate"|"disable") {
    if(mode==="rotate" && links[sub.id] && !window.confirm("旧订阅链接会立刻失效，确定重置？")) return
    if(mode==="disable" && !window.confirm("停用后客户端将无法刷新这个订阅，确定停用？")) return
    const path="clash/links/"+encodeURIComponent(sub.id)
    setSaving(true)
    try {
      if(mode==="disable") {
        await api(path,"DELETE")
        setView(current=>current?{...current,links:{...current.links,[sub.id]:false}}:current)
        toast.success("链接已停用")
        return
      }
      const link=await api<{path:string}>(path,mode==="rotate"?"POST":"GET",mode==="rotate"?{}:undefined)
      if(mode==="rotate") setView(current=>current?{...current,links:{...current.links,[sub.id]:true}}:current)
      const fullURL=new URL(link.path,window.location.origin).href
      if(mode==="download") {
        const a=document.createElement("a")
        a.href=fullURL
        a.download=sub.name+".yaml"
        a.referrerPolicy="no-referrer"
        a.click()
        return
      }
      try { await navigator.clipboard.writeText(fullURL); toast.success("订阅链接已复制") }
      catch { setLinkOpen(fullURL) }
    } catch (e) { toast.error(e instanceof Error?e.message:"订阅链接操作失败") }
    finally { setSaving(false) }
  }
  return <div className="flex min-w-0 flex-col gap-4 p-3 @xl/main:p-4">
    <section className="min-w-0 overflow-hidden rounded-xl border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-2 p-4">
        <div className="min-w-0 flex-1">
          <h2 className="text-base font-semibold">{page.title}<span className="ml-2 text-sm font-normal text-muted-foreground">{rows.length}</span></h2>
        </div>
        <Button disabled={saving} onClick={()=>change(freshItem(section,newId(),db,nodes))}><PlusIcon/>新增{page.item}</Button>
        <p className={"w-full "+noteClass}>{page.note}</p>
      </div>
      <Table>
        <TableHeader className="border-t bg-muted/40"><TableRow>
          {page.columns.map((h,i)=><TableHead className={i===0?"pl-4":""} key={h}>{h}</TableHead>)}
          <TableHead className="sticky right-0 bg-card pr-4 text-right">操作</TableHead>
        </TableRow></TableHeader>
        <TableBody>
          {rows.map((row,i)=><TableRow key={row.id}>
            {row.kind==="rules" && <TableCell className="pl-4"><div className="flex items-center gap-1">
              <Button variant="ghost" size="icon-xs" aria-label="上移" title="上移" disabled={saving||i===0} onClick={()=>move(i,-1)}><ArrowUpIcon/></Button>
              <Button variant="ghost" size="icon-xs" aria-label="下移" title="下移" disabled={saving||i===rows.length-1} onClick={()=>move(i,1)}><ArrowDownIcon/></Button>
            </div></TableCell>}
            {rowCells(row,db).map((cell,k)=><TableCell key={k} title={typeof cell==="string"?cell:undefined} className={"max-w-72 truncate "+(!k&&row.kind!=="rules"?"pl-4 font-medium":"")}>{cell}</TableCell>)}
            <TableCell className="sticky right-0 bg-card pr-3 text-right shadow-[-1px_0_var(--border)]">
              <div className="flex items-center justify-end gap-1">
                {row.kind==="subscriptions"&&(links[row.id]?<>
                  <Button variant="outline" size="sm" disabled={saving} onClick={()=>void linkAction(row,"copy")}><CopyIcon/>复制订阅链接</Button>
                  <DropdownMenu>
                    <DropdownMenuTrigger render={<Button size="icon-sm" variant="ghost" aria-label="订阅链接操作" disabled={saving}/>}><EllipsisIcon/></DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem onClick={()=>void linkAction(row,"download")}><DownloadIcon/>下载 YAML</DropdownMenuItem>
                      <DropdownMenuItem onClick={()=>void linkAction(row,"rotate")}>重置订阅链接</DropdownMenuItem>
                      <DropdownMenuItem variant="destructive" onClick={()=>void linkAction(row,"disable")}>停用订阅链接</DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </>:<Button variant="outline" size="sm" disabled={saving} onClick={()=>void linkAction(row,"rotate")}>启用订阅链接</Button>)}
                {row.kind==="rules"&&<Button size="icon-sm" variant="ghost" title={row.enabled?"停用":"启用"} aria-label={row.enabled?"停用":"启用"} disabled={saving}
                  onClick={()=>void persistEdit(applyItem(db,{...row,enabled:!row.enabled}))}><PowerIcon/></Button>}
                <Button size="icon-sm" variant="ghost" title="编辑" aria-label="编辑" disabled={saving} onClick={()=>change(removeMissing(row,nodes))}><PencilIcon/></Button>
                <Button size="icon-sm" variant="ghost" title="删除" aria-label="删除" className="text-destructive" disabled={saving} onClick={()=>void remove(row)}><Trash2Icon/></Button>
              </div>
            </TableCell>
          </TableRow>)}
          {!rows.length&&<TableRow><TableCell colSpan={page.columns.length+1} className="h-28 text-center text-muted-foreground">暂无{page.item}，点击右上角新增</TableCell></TableRow>}
        </TableBody>
      </Table>
    </section>
    <Drawer open={draft?.kind===section} onOpenChange={open=>{if(!open) change(null)}} swipeDirection={mobile?"down":"right"}>
      <DrawerContent style={mobile?{}:{width:section==="templates"?"min(44rem, 94vw)":"min(30rem, 94vw)"}}>
        <DrawerHeader>
          <DrawerTitle>{editing?"编辑":"新增"}{page.item}</DrawerTitle>
          <DrawerDescription>{page.note}</DrawerDescription>
        </DrawerHeader>
        {draft && <form className="flex min-h-0 flex-1 flex-col" onSubmit={e=>{e.preventDefault();if(!saving)void save(draft)}}>
          <div className="flex flex-1 flex-col gap-4 overflow-y-auto p-4">
            <EditorFields row={draft} db={db} nodes={nodes} set={change}/>
          </div>
          {error && <p className="px-4 pb-3 text-sm text-destructive" role="alert">{error}</p>}
          <DrawerFooter className="flex-row justify-end border-t pt-3">
            <Button type="button" variant="outline" onClick={()=>change(null)}>取消</Button>
            <Button type="submit" disabled={saving}>{saving?"保存中…":"保存"}</Button>
          </DrawerFooter>
        </form>}
      </DrawerContent>
    </Drawer>
    <Drawer open={!!linkOpen} onOpenChange={open=>{if(!open)setLinkOpen("")}} swipeDirection={mobile?"down":"right"}>
      <DrawerContent style={mobile?{}:{width:"min(36rem, 94vw)"}}>
        <DrawerHeader>
          <DrawerTitle>订阅链接</DrawerTitle>
          <DrawerDescription>可复制到 Clash、Mihomo 或 Clash Claw 的订阅地址。</DrawerDescription>
        </DrawerHeader>
        <div className="p-4"><Field label="URL"><Input value={linkOpen} readOnly onFocus={e=>e.currentTarget.select()}/></Field></div>
        <DrawerFooter><Button onClick={()=>setLinkOpen("")}>完成</Button></DrawerFooter>
      </DrawerContent>
    </Drawer>
  </div>
}
