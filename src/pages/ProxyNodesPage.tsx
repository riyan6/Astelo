import { useEffect, useState, type FormEvent } from "react"
import { LinkIcon, PencilIcon, PlusIcon, RefreshCwIcon, Trash2Icon } from "lucide-react"
import { toast } from "sonner"

import { PageLoadError } from "@/components/loading-screen"
import { useGlobalLoading } from "@/lib/loading"
import { ProfileFields, ProfileLinkField } from "@/components/proxy-profile-fields"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { blankProfile, editableProfile, parseProfile, validateProfile, type ProfileMetadata } from "@/lib/exit-profiles"
import { api, endpoint, saveGridOrder, setProxyNodeCount } from "@/lib/network"

import { SortScope, SortableGridRow } from "@/components/subscription-sort"
import { moveGridRows, orderGrid } from "@/lib/grid-order"

type Node = ProfileMetadata & {id:string; revision:number}
type NodeView = {nodes:Node[];gridOrder?:string[]}
const initialDraft = () => blankProfile({host:"", port:443}, "Shadowsocks")

export default function ProxyNodesPage() {
  const [view, setView] = useState<NodeView|null>(null)
  const [loadError, setLoadError] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [mode, setMode] = useState<"manual"|"import"|"review"|"edit"|null>(null)
  const [selected, setSelected] = useState<Node|null>(null)
  const [draft, setDraft] = useState(initialDraft)
  const [raw, setRaw] = useState("")
  useEffect(()=>{
    let live=true
    void api<NodeView>("proxy-nodes").then(v=>{if(live)setView(v)}).catch(e=>{if(live)setLoadError(e instanceof Error&&e.message?e.message:"读取节点失败")})
    return ()=>{ live=false }
  },[])
  useEffect(()=>{
    if(view) setProxyNodeCount(view.nodes.length)
  },[view])
  useGlobalLoading(!view && !loadError, "正在读取节点")
  async function refresh(){
    setLoadError("")
    setBusy(true)
    try {setView(await api<NodeView>("proxy-nodes"))}
    catch(e){setLoadError(e instanceof Error&&e.message?e.message:"刷新失败")}
    finally{setBusy(false)}
  }
  function choose(next:typeof mode,node:Node|null=null) {
    setMode(next)
    setSelected(node)
    setDraft(node?editableProfile(node):initialDraft())
    setRaw("")
    setError("")
  }
  const path=(node:Node)=>"proxy-nodes/"+encodeURIComponent(node.id)
  const match=(node:Node)=>({"If-Match":'"'+node.revision+'"'})
  async function submit(e:FormEvent) {
    e.preventDefault()
    if (busy) return
    if (mode==="import"){
      const p=parseProfile(raw)
      if(typeof p==="string"){setError(p);return}
      setDraft(p)
      setRaw("")
      setError("")
      setMode("review")
      return
    }
    const p={...draft,name:draft.name.trim(),host:draft.host.trim(),port:draft.port.trim()}
    const issue=!p.name || p.name.includes(",")?"请填写节点名称（不含逗号）":validateProfile(p,!!selected)
    if(issue){setError(issue);return}
    setBusy(true)
    try {
      const body={...p,port:Number(p.port)}
      const v=selected?await api<NodeView>(path(selected),"PUT",body,match(selected)):await api<NodeView>("proxy-nodes","POST",body)
      setView(v)
      choose(null)
      toast.success("节点已保存")
    }catch(e){setError(e instanceof Error?e.message:"保存失败")}
    finally{setBusy(false)}
  }
  async function remove(n:Node){
    if(busy||!window.confirm("删除节点「"+n.name+"」？"))return
    setBusy(true)
    try {
      setView(await api<NodeView>(path(n),"DELETE",undefined,match(n)))
      toast.success("节点已删除")
    }catch(e){toast.error(e instanceof Error?e.message:"删除失败")}
    finally{setBusy(false)}
  }
  if(!view) {
    if(loadError) return <PageLoadError message={loadError} onRetry={()=>void refresh()}/>
    return null
  }
  const rows = orderGrid(view.nodes,view.gridOrder)
  async function move(from:number,to:number) {
    if (busy) return
    setBusy(true)
    try {
      const result=await saveGridOrder("proxy-nodes",moveGridRows(rows,rows,from,to))
      setView(current=>current?{...current,gridOrder:result.order}:current)
      setView(await api<NodeView>("proxy-nodes"))
    } catch(e) {
      toast.error(e instanceof Error?e.message:"顺序保存失败")
      try {setView(await api<NodeView>("proxy-nodes"))}
      catch {setLoadError("刷新失败")}
    } finally {setBusy(false)}
  }
  return <div className="p-3 @xl/main:p-4">
    <section className="min-w-0 overflow-hidden rounded-xl border bg-card">
      <div className="flex flex-wrap items-center gap-2 p-4">
        <h2 className="mr-auto text-base font-semibold">节点管理 <span className="ml-1 text-sm font-normal text-muted-foreground">{view?.nodes.length??""}</span></h2>
        <Button size="icon-sm" variant="ghost" title="刷新节点" aria-label="刷新节点" disabled={busy} onClick={()=>void refresh()}><RefreshCwIcon/></Button>
        <Button variant="outline" size="sm" disabled={!view||busy} onClick={()=>choose("import")}><LinkIcon/>粘贴链接</Button>
        <Button size="sm" disabled={!view||busy} onClick={()=>choose("manual")}><PlusIcon/>新增节点</Button>
        <p className="w-full text-sm text-muted-foreground">独立协议节点可用于策略组或分流规则，不参与线路转发和首页拓扑。</p>
        {loadError&&<p role="alert" className="w-full text-sm text-destructive">{loadError}</p>}
      </div>
      <SortScope ids={rows.map(n=>n.id)} onMove={(from,to)=>void move(from,to)}>
      <Table>
        <TableHeader className="border-t bg-muted/40"><TableRow>
          <TableHead className="w-10 px-1" aria-label="排序"/><TableHead className="pl-4">节点名称</TableHead><TableHead>协议</TableHead><TableHead>地址</TableHead>
          <TableHead>端口</TableHead><TableHead>配置</TableHead><TableHead className="pr-4 text-right">操作</TableHead>
        </TableRow></TableHeader>
        <TableBody>
          {rows.map(n=><SortableGridRow key={n.id} id={n.id} label={n.name} disabled={busy || rows.length<2}>
            <TableCell className="pl-4 font-medium">{n.name}</TableCell>
            <TableCell><Badge variant="secondary">{n.protocol}</Badge></TableCell>
            <TableCell title={endpoint(n.host,n.port)}>{n.host}</TableCell><TableCell>{n.port}</TableCell>
            <TableCell>{n.protocol==="Vless"?"REALITY · Vision":n.method}</TableCell>
            <TableCell className="pr-3 text-right">
              <Button size="icon-sm" variant="ghost" title="编辑" aria-label={"编辑 "+n.name} disabled={busy} onClick={()=>choose("edit",n)}><PencilIcon/></Button>
              <Button size="icon-sm" variant="ghost" title="删除" className="text-destructive" aria-label={"删除 "+n.name} disabled={busy} onClick={()=>void remove(n)}><Trash2Icon/></Button>
            </TableCell>
          </SortableGridRow>)}
          {!view.nodes.length&&<TableRow><TableCell colSpan={7} className="h-28 text-center text-muted-foreground">
            还没有节点，点击新增或粘贴 ss://、vless:// 链接
          </TableCell></TableRow>}
        </TableBody>
      </Table>
      </SortScope>
    </section>
    <Sheet open={!!mode} onOpenChange={open=>{if(!open&&!busy)choose(null)}}>
      <SheetContent className="gap-0 data-[side=right]:w-full data-[side=right]:sm:max-w-md">
        <SheetHeader className="shrink-0 border-b pr-11">
          <SheetTitle>{mode==="import"?"粘贴链接":mode==="review"?"核对导入信息":mode==="edit"?"编辑节点":"新增节点"}</SheetTitle>
          <SheetDescription>客户端直接使用此节点的实际地址和端口。</SheetDescription>
        </SheetHeader>
        {mode&&<form className="flex min-h-0 flex-1 flex-col text-sm" autoComplete="off" onSubmit={submit} onChange={()=>setError("")}>
          <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
            {mode==="import"?<ProfileLinkField raw={raw} setRaw={setRaw}/>:
              <ProfileFields draft={draft} setDraft={setDraft} allowProtocolChange={mode==="manual"} editing={!!selected} requireName/>}
          </div>
          <div className="shrink-0 space-y-2 border-t p-4">
            {error&&<p role="alert" className="text-sm text-destructive">{error}</p>}
            <div className="flex justify-end gap-2">
              <Button type="button" variant="outline" disabled={busy} onClick={()=>choose(null)}>取消</Button>
              <Button type="submit" disabled={busy}>{mode==="import"?"解析链接":"保存节点"}</Button>
            </div>
          </div>
        </form>}
      </SheetContent>
    </Sheet>
  </div>
}
