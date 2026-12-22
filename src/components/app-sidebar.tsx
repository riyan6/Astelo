import type * as React from "react"
import {
  ArrowLeftRightIcon,
  ActivityIcon,
  CommandIcon,
  GlobeIcon,
  NetworkIcon,
  HistoryIcon,
  LayoutDashboardIcon,
  RouteIcon,
  RssIcon,
  ListOrderedIcon,
  WorkflowIcon,
  LibraryIcon,
  FileSlidersIcon,
  Settings2Icon,
} from "lucide-react"
import { Link } from "react-router-dom"

import { useNetwork } from "@/lib/network"
import { NavMain } from "@/components/nav-main"
import { NavUser } from "@/components/nav-user"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar"

export function AppSidebar(props: React.ComponentProps<typeof Sidebar>) {
  const { lines, exits, rules, email, proxyNodeCount, subscriptionCount } = useNetwork()
  const { setOpenMobile } = useSidebar()
  return (
    <Sidebar collapsible="offcanvas" {...props}>
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              className="h-10 gap-2.5"
              render={<Link to="/dashboard" onClick={() => setOpenMobile(false)} />}
            >
              <CommandIcon className="size-5! shrink-0" />
              <span className="truncate text-base font-semibold">Astelo</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        <NavMain items={[{ title: "控制台", url: "/dashboard", icon: <LayoutDashboardIcon /> }]} />
        <NavMain
          label="资源管理"
          items={[
            { title: "线路管理", url: "/lines", icon: <RouteIcon />, count: lines.length },
            { title: "落地管理", url: "/exits", icon: <GlobeIcon />, count: exits.length },
            { title: "转发管理", url: "/forwards", icon: <ArrowLeftRightIcon />, count: rules.length },
            { title: "节点管理", url: "/nodes", icon: <NetworkIcon />, count: proxyNodeCount },
          ]}
        />
        <NavMain
          label="订阅管理"
          items={[
            { title: "订阅管理", url: "/subscriptions", icon: <RssIcon />, count: subscriptionCount },
            { title: "规则管理", url: "/subscriptions/rules", icon: <ListOrderedIcon /> },
            { title: "策略管理", url: "/subscriptions/policies", icon: <WorkflowIcon /> },
            { title: "规则集", url: "/subscriptions/sets", icon: <LibraryIcon /> },
            { title: "配置模板", url: "/subscriptions/templates", icon: <FileSlidersIcon /> },
          ]}
        />
        <NavMain
          label="网络质量"
          items={[{ title: "延迟分析", url: "/latency", icon: <ActivityIcon /> }]}
        />
        <NavMain
          label="系统"
          items={[
            { title: "操作日志", url: "/logs", icon: <HistoryIcon /> },
            { title: "系统设置", url: "/settings", icon: <Settings2Icon /> },
          ]}
        />
      </SidebarContent>
      <SidebarFooter>
        <NavUser user={{ name: "管理员", email: email, avatar: "" }} />
      </SidebarFooter>
    </Sidebar>
  )
}
