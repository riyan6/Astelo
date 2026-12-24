import type { ReactNode } from "react"
import {
  closestCenter, DndContext, KeyboardSensor, PointerSensor, useSensor, useSensors,
} from "@dnd-kit/core"
import { restrictToVerticalAxis } from "@dnd-kit/modifiers"
import {
  arrayMove, SortableContext, sortableKeyboardCoordinates, useSortable, verticalListSortingStrategy,
} from "@dnd-kit/sortable"
import { CSS } from "@dnd-kit/utilities"
import { GripVerticalIcon, XIcon } from "lucide-react"
import { TableCell, TableRow } from "@/components/ui/table"
import type { Choice } from "@/lib/subscriptions"

type Move = (from:number,to:number)=>void
export function SortScope({ids,onMove,children}:{ids:string[];onMove:Move;children:ReactNode}) {
  const sensors = useSensors(
    useSensor(PointerSensor,{activationConstraint:{distance:4}}),
    useSensor(KeyboardSensor,{coordinateGetter:sortableKeyboardCoordinates}),
  )
  return <DndContext sensors={sensors} collisionDetection={closestCenter} modifiers={[restrictToVerticalAxis]}
    onDragEnd={({active,over})=>{
      if (!over || active.id===over.id) return
      const from=ids.indexOf(String(active.id)), to=ids.indexOf(String(over.id))
      if(from>=0 && to>=0) onMove(from,to)
    }}>
    <SortableContext items={ids} strategy={verticalListSortingStrategy}>{children}</SortableContext>
  </DndContext>
}

function useGrip(id:string,label:string,disabled=false) {
  const { attributes,listeners,setNodeRef,setActivatorNodeRef,transform,transition,isDragging }=useSortable({id,disabled})
  const style={transform:CSS.Translate.toString(transform),transition,...(isDragging?{zIndex:5,position:"relative" as const}:{})}
  const handle=<button type="button" ref={setActivatorNodeRef} data-base-ui-swipe-ignore="" disabled={disabled}
    className="inline-flex size-7 shrink-0 touch-none cursor-grab items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring active:cursor-grabbing"
    {...attributes} {...listeners} aria-label={"拖动排序："+label} title="拖动排序，或按空格后用上下键移动">
    <GripVerticalIcon className="size-4"/>
  </button>
  return {setNodeRef,style,handle}
}

export function OrderedTableRow({id,index,disabled,label,children}:{
  id:string; index:number;disabled:boolean;label:string;children:ReactNode
}) {
  const {setNodeRef,style,handle}=useGrip(id,label,disabled)
  return <TableRow ref={setNodeRef} style={style} className="bg-card">
    <TableCell className="w-20 pl-3"><div className="flex items-center gap-1.5 text-xs tabular-nums text-muted-foreground">{handle}{index+1}</div></TableCell>
    {children}
  </TableRow>
}

// Resource tables use a compact handle without reintroducing a serial-number column.
export function SortableGridRow({id,disabled,label,children}:{
  id:string; disabled:boolean; label:string; children:ReactNode
}) {
  const {setNodeRef,style,handle}=useGrip(id,label,disabled)
  return <TableRow ref={setNodeRef} style={style} className="bg-card">
    <TableCell className="w-10 px-1">{handle}</TableCell>
    {children}
  </TableRow>
}

function OrderedChoice({item,remove}:{item:Choice;remove?:()=>void}) {
  const {setNodeRef,style,handle}=useGrip(item.id,item.name)
  return <li ref={setNodeRef} style={style} className="flex min-h-10 items-center gap-2 bg-card px-2 py-1 text-sm">
    {handle}<span className="min-w-0 flex-1 wrap-anywhere">{item.name}</span>
    {item.detail&&<span className="max-w-1/2 truncate text-xs text-muted-foreground" title={item.detail}>{item.detail}</span>}
    {remove&&<button type="button" aria-label={"移除 "+item.name} onClick={remove} className="cursor-pointer rounded p-1 text-muted-foreground hover:bg-muted"><XIcon className="size-4"/></button>}
  </li>
}

export function OrderedChoices({items,onChange,removable=false}:{items:Choice[];onChange:(ids:string[])=>void;removable?:boolean}) {
  const ids=items.map(item=>item.id)
  return <SortScope ids={ids} onMove={(from,to)=>onChange(arrayMove(ids,from,to))}>
    <ul className="max-h-52 divide-y overflow-y-auto rounded-lg border">
      {items.map(item=><OrderedChoice key={item.id} item={item}
        remove={removable?()=>onChange(ids.filter(id=>id!==item.id)):undefined}/>)}
    </ul>
  </SortScope>
}
