import { useEffect, useState, type ReactNode } from "react"
import { Link } from "react-router-dom"
import {
  CopyIcon, DownloadIcon, EllipsisIcon,
  PencilIcon, PlusIcon, PowerIcon, Trash2Icon,
} from "lucide-react"
import { toast } from "sonner"
import { arrayMove } from "@dnd-kit/sortable"
import { OrderedChoices, OrderedTableRow, SortScope } from "@/components/subscription-sort"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Drawer, DrawerContent, DrawerDescription, DrawerFooter, DrawerHeader, DrawerTitle } from "@/components/ui/drawer"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { useIsMobile } from "@/hooks/use-mobile"
import { copyLink } from "@/lib/copy-link"
import { PageLoadError } from "@/components/loading-screen"
import { useGlobalLoading } from "@/lib/loading"
import { api, devSubscriptionDomain, newId, setSubscriptionCount } from "@/lib/network"
import {
  entries, freshItem, includedPolicies, includedRules, matchTypes, named,
  includedNodeCount, policyChoices, referencedBy, ruleName, ruleTargetOptions, targetName, validateRow,
  type Choice, type ClashView, type Endpoint, type Library, type Row, type Section, type Subscription,
} from "@/lib/subscriptions"

const pages = {
  subscriptions:{title:"订阅管理",item:"订阅",columns:["订阅名称","配置模板","节点","策略组","规则","兜底策略"],note:"在「更多」中复制订阅链接。Clash 包含完整配置，v2rayN 只包含节点。"},
  rules:{title:"分流规则",item:"规则",columns:["顺序","匹配类型","匹配内容","目标策略","状态"],note:"拖动左侧手柄调整匹配顺序，首条命中即停止，可直接选转发或独立节点。MATCH 始终在最后。"},
  policies:{title:"策略组",item:"策略",columns:["顺序","策略名称","类型","成员范围","检测地址","检测周期"],note:"拖动左侧手柄调整默认导出顺序。成员可以是转发、独立节点、内置策略或其他策略组。"},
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
  return <Field label={label}><select required aria-label={label} className={selectClass} value={value}
    onChange={e=>onChange(e.target.value as T)}>
    {!items.some(([id])=>id===value) && <option value="">请选择</option>}
    {items.map(([id,name])=><option key={id} value={id}>{name}</option>)}
  </select></Field>
}
function Checkbox({label,checked,onChange}:{label:string;checked:boolean;onChange:(v:boolean)=>void}) {
  return <label className="flex cursor-pointer items-center gap-2 text-sm"><input type="checkbox" checked={checked} className="size-4 accent-teal-600" onChange={e=>onChange(e.target.checked)}/>{label}</label>
}
function Checks({title,items,selected,onChange}:{
  title:string; items:Choice[]; selected:string[]; onChange:(ids:string[])=>void
}) {
  const all=items.every(x=>selected.includes(x.id))
  return <fieldset className="min-w-0">
    <legend className="mb-2 flex w-full items-center justify-between gap-2 text-sm font-medium">
      <span>{title} <span className="ml-1 text-xs font-normal text-muted-foreground">{selected.length} / {items.length}</span></span>
      {items.length>0 && <button type="button" className="cursor-pointer text-xs font-medium text-teal-700 hover:underline dark:text-teal-300" onClick={()=>onChange(all ? [] : [...new Set([...selected,...items.map(x=>x.id)])])}>{all?"清空":"全选"}</button>}
    </legend>
    <div className="max-h-52 divide-y overflow-y-auto rounded-lg border">
      {items.map(x=><label key={x.id} className="flex min-h-10 cursor-pointer items-center gap-2 px-3 py-2 hover:bg-muted/60">
        <input className="size-4 shrink-0 accent-teal-600" type="checkbox" checked={selected.includes(x.id)}
          onChange={e=>onChange(e.target.checked?[...selected,x.id]:selected.filter(id=>id!==x.id))}/>
        <span className="min-w-0 grow wrap-anywhere">{x.name}</span>
        {x.detail && <span title={x.detail} className="max-w-1/2 shrink-0 truncate text-xs text-muted-foreground">{x.detail}</span>}
      </label>)}
      {!items.length && <div className="p-3 text-sm text-muted-foreground">暂无可选项</div>}
    </div>
  </fieldset>
}

function SubscriptionFields({row,db,nodes,set}:{row:Subscription;db:Library;nodes:Endpoint[];set:(v:Row)=>void}) {
  const groups=includedPolicies(db,row)
  const count=includedNodeCount(groups,row,nodes,db.rules)
  return <>
    <Select label="配置模板" value={row.template} items={names(db.templates)} onChange={template=>set({...row,template})}/>
    {!db.templates.length && <Link className="underline" to="/subscriptions/templates">先创建配置模板</Link>}
    <Checks title="分流规则" items={db.rules.map(r=>({id:r.id,name:ruleName(db,r),detail:r.enabled?targetName(db,r.target,nodes):"已停用"}))}
      selected={row.rules} onChange={rules=>set({...row,rules})}/>
    <Select label="兜底策略 · MATCH" value={row.fallback} items={names(ruleTargetOptions(db,nodes))} onChange={fallback=>set({...row,fallback})}/>
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2 text-sm font-medium">
        <span>策略组 <span className="text-xs font-normal text-muted-foreground">{groups.length} 组 · {count} 个节点</span></span>
        {!!row.policyOrder?.length&&<button type="button" className="cursor-pointer text-xs text-teal-700 hover:underline dark:text-teal-300" onClick={()=>set({...row,policyOrder:[]})}>恢复默认顺序</button>}
      </div>
      {groups.length>0 && <OrderedChoices items={groups.map(g=>({...g,detail:policyTypes[g.type]}))}
        onChange={policyOrder=>set({...row,policyOrder})}/>}
      {row.nodes.length>0 ? <div className="space-y-1 rounded-lg bg-muted p-3 text-sm">
        <p>保留旧订阅的节点范围。改用自动关联后，将按当前规则和兜底策略重新计算节点。</p>
        <button type="button" className="cursor-pointer font-medium text-teal-700 hover:underline dark:text-teal-300"
          onClick={()=>set({...row,nodes:[],policies:[]})}>改用策略组节点</button>
      </div> : <p className={noteClass}>按规则、策略组和兜底策略自动关联。{groups.length>1?"拖动可单独调整本订阅的组顺序。":""}</p>}
    </div>
  </>
}

function PolicyMembers({row,db,nodes,set}:{row:Library["policies"][number];db:Library;nodes:Endpoint[];set:(v:Row)=>void}) {
  const choices=policyChoices(db,row.id,nodes)
  const byID=new Map(choices.map(c=>[c.id,c]))
  const chosen=row.members.map(id=>byID.get(id)??{id,name:"失效转发",detail:"已停用或删除"})
  const changeMembers=(members:string[])=>set({...row,members})
  return <>
    <Checkbox label="使用全部可用转发（不含独立节点）" checked={row.all} onChange={all=>set({...row,all})}/>
    {!row.all && <>
      <Checks title="指定成员" items={choices} selected={row.members} onChange={changeMembers}/>
      {chosen.length>0&&<div className="space-y-2">
        <p className="text-sm font-medium">成员顺序 <span className="text-xs font-normal text-muted-foreground">拖动调整</span></p>
        <OrderedChoices items={chosen} onChange={changeMembers} removable/>
      </div>}
    </>}
  </>
}

function RulesEditor({db,row,nodes,set}:{db:Library;row:Library["rules"][number];nodes:Endpoint[];set:(v:Row)=>void}) {
  const hints:Record<string,string>={"IP-CIDR":"192.168.0.0/16","IP-CIDR6":"fd00::/8",GEOIP:"CN",GEOSITE:"cn","DOMAIN-KEYWORD":"github"}
  return <>
    <Select label="匹配类型" value={row.match} items={options(matchTypes)} onChange={match=>set({...row,match,value:match==="RULE-SET"?db.sets[0]?.id??"":""})}/>
    {row.match==="RULE-SET" ? <>
      <Select label="规则集" value={row.value} items={names(db.sets)} onChange={value=>set({...row,value})}/>
      {!db.sets.length && <Link className="text-sm underline" to="/subscriptions/sets">先创建规则集</Link>}
    </> : <Field label="匹配内容"><Input required value={row.value} placeholder={hints[row.match]??"example.com"}
      onChange={e=>set({...row,value:e.target.value})}/></Field>}
    <Select label="目标策略" value={row.target} items={names(ruleTargetOptions(db,nodes))} onChange={target=>set({...row,target})}/>
    <Checkbox label="启用规则" checked={row.enabled} onChange={enabled=>set({...row,enabled})}/>
  </>
}

function EditorFields({row,db,nodes,set}:{row:Row;db:Library;nodes:Endpoint[];set:(v:Row)=>void}) {
  if (row.kind==="rules") return <RulesEditor row={row} db={db} nodes={nodes} set={set}/>
  const title=pages[row.kind].item+"名称"
  return <>
    <Field label={title}><Input required maxLength={100} value={row.name} placeholder={"输入"+title} onChange={e=>set({...row,name:e.target.value})}/></Field>
    {row.kind==="subscriptions" && <SubscriptionFields db={db} row={row} nodes={nodes} set={set}/>}
    {row.kind==="policies" && <>
      <Select label="策略类型" value={row.type} items={Object.entries(policyTypes).map(([k,v])=>[k,v+" · "+k] as const)} onChange={type=>set({...row,type})}/>
      <PolicyMembers row={row} db={db} nodes={nodes} set={set}/>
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

function rowCells(row:Row,db:Library,nodes:Endpoint[]) {
  switch (row.kind) {
    case "subscriptions": {
      const groups=includedPolicies(db,row)
      return [row.name,named(db.templates,row.template),includedNodeCount(groups,row,nodes,db.rules),groups.length,includedRules(db,row).length+" + MATCH",targetName(db,row.fallback,nodes)]
    }
    case "rules":return [<Badge variant="secondary">{row.match}</Badge>,row.match==="RULE-SET"?named(db.sets,row.value):row.value,targetName(db,row.target,nodes),<span className={row.enabled?"text-teal-700 dark:text-teal-300":"text-muted-foreground"}>{row.enabled?"已启用":"已停用"}</span>]
    case "policies":return [row.name,policyTypes[row.type]+" · "+row.type,row.all?"全部可用转发":row.members.length+" 个成员",row.type==="select"?"—":row.url,row.type==="select"?"—":row.interval+" 秒"]
    case "sets":return [row.name,row.source==="inline"?"内联":"远程",row.behavior,row.source==="inline"?"—":row.format,row.source==="inline"?entries(row).length+" 条":row.url,row.source==="inline"?"—":row.interval+" 秒"]
    case "templates":return [row.name,db.subscriptions.filter(s=>s.template===row.id).length+" 份"]
  }
}

function applyItem(db:Library,item:Row):Library {
  const rows:Row[]=db[item.kind]
  return {...db,[item.kind]:rows.some(r=>r.id===item.id)?rows.map(r=>r.id===item.id?item:r):[...rows,item]}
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
    void api<ClashView>("clash").then(v=>{if(active)setView(v)}).catch(e=>{if(active)setLoadError(e instanceof Error&&e.message?e.message:"读取订阅配置失败")})
    return ()=>{active=false}
  },[retry])
  useEffect(()=>{
    if(view) setSubscriptionCount(view.library.subscriptions.length)
  },[view])
  useGlobalLoading(!view && !loadError, "正在读取订阅配置")
  if(!view) {
    if(loadError) return <PageLoadError message={loadError} onRetry={()=>{setLoadError("");setRetry(n=>n+1)}}/>
    return null
  }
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
    const normalized=row.kind==="rules"?{...row,value:row.value.trim()}:
      row.kind==="policies"&&row.all?{...row,name:row.name.trim(),members:[]}:{...row,name:row.name.trim()}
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
    const next={...db,[section]:rows.filter(r=>r.id!==row.id)}
    if (row.kind==="policies") {
      next.subscriptions=db.subscriptions.map(s=>({...s,policyOrder:s.policyOrder?.filter(id=>id!==row.id)}))
    }
    await persistEdit(next,"已删除")
  }
  async function move(from:number,to:number) {
    if (saving || (section!=="rules" && section!=="policies") || !view) return
    const next={...db,[section]:arrayMove(rows,from,to)}
    setSaving(true)
    setView({...view,library:next})
    try { await update(next) }
    catch(e) {
      setView(view)
      toast.error(e instanceof Error?e.message:"顺序保存失败")
    } finally { setSaving(false) }
  }
  async function linkAction(sub:Subscription,mode:"clash"|"v2rayn"|"download"|"rotate"|"disable",accelerated=false) {
    if(mode==="rotate" && links[sub.id] && !window.confirm("Clash 和 v2rayN 的旧链接会同时失效，确定重置？")) return
    if(mode==="disable" && !window.confirm("Clash 和 v2rayN 都将无法刷新这个订阅，确定停用？")) return
    const path="clash/links/"+encodeURIComponent(sub.id)
    setSaving(true)
    try {
      if(mode==="disable") {
        await api(path,"DELETE")
        setView(current=>current?{...current,links:{...current.links,[sub.id]:false}}:current)
        toast.success("链接已停用")
        return
      }
      const url=api<{path:string;v2raynPath:string;accelerationDomain?:string}>(path,mode==="rotate"?"POST":"GET",mode==="rotate"?{}:undefined).then(link=>{
        if(mode==="rotate") setView(current=>current?{...current,links:{...current.links,[sub.id]:true}}:current)
        const target=mode==="v2rayn"?link.v2raynPath:link.path
        if(!target) throw Error("未获取到订阅链接，请检查管理端版本")
        if(accelerated) {
          const domain=link.accelerationDomain ?? devSubscriptionDomain()
          if(!domain) throw Error("请先在系统设置中填写加速订阅域名")
          return new URL(target,"https://"+domain).href
        }
        // 下载留在同源以保留文件名；复制的订阅则必须让外部客户端也能访问。
        const origin = mode === "download" ? window.location.origin :
          import.meta.env.ASTELO_PUBLIC_LINK_ORIGIN || window.location.origin
        return new URL(target,origin).href
      })
      if(mode==="download") {
        const a=document.createElement("a")
        a.href=await url
        a.download=sub.name+".yaml"
        a.referrerPolicy="no-referrer"
        a.click()
        return
      }
      const manual=await copyLink(url)
      if(manual) setLinkOpen(manual)
      else toast.success((mode==="v2rayn"?"v2rayN":"Clash")+(accelerated?" 加速订阅链接已复制":" 订阅链接已复制"))
    } catch (e) { toast.error(e instanceof Error?e.message:"订阅链接操作失败") }
    finally { setSaving(false) }
  }
  return <div className="flex min-w-0 flex-col gap-4 p-3 @xl/main:p-4">
    <section className="min-w-0 overflow-hidden rounded-xl border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-2 p-4">
        <div className="min-w-0 flex-1">
          <h2 className="text-base font-semibold">{page.title}<span className="ml-2 text-sm font-normal text-muted-foreground">{rows.length}</span></h2>
        </div>
        <Button disabled={saving} onClick={()=>change(freshItem(section,newId(),db))}><PlusIcon/>新增{page.item}</Button>
        <p className={"w-full "+noteClass}>{page.note}</p>
      </div>
      <SortScope ids={rows.map(row=>row.id)} onMove={move}>
      <Table>
        <TableHeader className="border-t bg-muted/40"><TableRow>
          {page.columns.map((h,i)=><TableHead className={i===0?"pl-4":""} key={h}>{h}</TableHead>)}
          <TableHead className="sticky right-0 bg-card pr-4 text-right">操作</TableHead>
        </TableRow></TableHeader>
        <TableBody>
          {rows.map((row,i)=>{
            const cells=<>
            {rowCells(row,db,nodes).map((cell,k)=><TableCell key={k} title={typeof cell==="string"?cell:undefined} className={"max-w-72 truncate "+(!k&&row.kind!=="rules"&&row.kind!=="policies"?"pl-4 font-medium":"")}>{cell}</TableCell>)}
            <TableCell className="sticky right-0 bg-card pr-3 text-right shadow-[-1px_0_var(--border)]">
              <div className="flex items-center justify-end gap-1">
                {row.kind==="subscriptions"&&(links[row.id]?
                  <DropdownMenu>
                    <DropdownMenuTrigger aria-label={row.name+"更多操作"} render={<Button size="sm" variant="ghost" title="更多操作" disabled={saving}/>}>
                      <EllipsisIcon/><span className="hidden @xl/main:inline">更多</span>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end" className="w-60">
                      <DropdownMenuItem onClick={()=>void linkAction(row,"clash")}><CopyIcon/>复制 Clash 订阅链接</DropdownMenuItem>
                      <DropdownMenuItem onClick={()=>void linkAction(row,"v2rayn")}><CopyIcon/>复制 v2rayN 订阅链接</DropdownMenuItem>
                      <DropdownMenuItem onClick={()=>void linkAction(row,"clash",true)}><CopyIcon/>复制 Clash 加速订阅链接</DropdownMenuItem>
                      <DropdownMenuItem onClick={()=>void linkAction(row,"v2rayn",true)}><CopyIcon/>复制 v2rayN 加速订阅链接</DropdownMenuItem>
                      <DropdownMenuItem onClick={()=>void linkAction(row,"download")}><DownloadIcon/>下载 YAML</DropdownMenuItem>
                      <DropdownMenuSeparator/>
                      <DropdownMenuItem onClick={()=>void linkAction(row,"rotate")}>重置订阅链接</DropdownMenuItem>
                      <DropdownMenuItem variant="destructive" onClick={()=>void linkAction(row,"disable")}>停用订阅链接</DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                :<Button variant="outline" size="sm" disabled={saving} onClick={()=>void linkAction(row,"rotate")}>启用订阅链接</Button>)}
                {row.kind==="rules"&&<Button size="icon-sm" variant="ghost" title={row.enabled?"停用":"启用"} aria-label={row.enabled?"停用":"启用"} disabled={saving}
                  onClick={()=>void persistEdit(applyItem(db,{...row,enabled:!row.enabled}))}><PowerIcon/></Button>}
                <Button size="icon-sm" variant="ghost" title="编辑" aria-label="编辑" disabled={saving} onClick={()=>change(row)}><PencilIcon/></Button>
                <Button size="icon-sm" variant="ghost" title="删除" aria-label="删除" className="text-destructive" disabled={saving} onClick={()=>void remove(row)}><Trash2Icon/></Button>
              </div>
            </TableCell>
            </>
            return row.kind==="rules"||row.kind==="policies"
              ? <OrderedTableRow key={row.id} id={row.id} index={i} disabled={saving} label={row.kind==="rules"?ruleName(db,row):row.name}>{cells}</OrderedTableRow>
              : <TableRow key={row.id}>{cells}</TableRow>
          })}
          {!rows.length&&<TableRow><TableCell colSpan={page.columns.length+1} className="h-28 text-center text-muted-foreground">暂无{page.item}，点击右上角新增</TableCell></TableRow>}
        </TableBody>
      </Table>
      </SortScope>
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
          <DrawerTitle>{linkOpen.endsWith(".txt")?"v2rayN":"Clash"} 订阅链接</DrawerTitle>
          <DrawerDescription>浏览器未允许自动复制，请手动复制下方地址。</DrawerDescription>
        </DrawerHeader>
        <div className="p-4"><Field label="URL"><Input value={linkOpen} readOnly onFocus={e=>e.currentTarget.select()}/></Field></div>
        <DrawerFooter><Button onClick={()=>setLinkOpen("")}>完成</Button></DrawerFooter>
      </DrawerContent>
    </Drawer>
  </div>
}
