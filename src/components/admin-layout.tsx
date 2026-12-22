import { Suspense, useEffect, useState, type CSSProperties } from "react"
import { PendingLines } from "./line-status"
import { GlobalLoadingFallback, PageLoadError } from "./loading-screen"
import { useGlobalLoading } from "@/lib/loading"
import { startNetwork, useNetwork } from "@/lib/network"
import { Outlet, useLocation } from "react-router-dom"

import { AppSidebar } from "@/components/app-sidebar"
import { SiteHeader } from "@/components/site-header"
import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar"

const ROUTE_TITLES: Record<string, string> = {
  "/dashboard": "控制台概览",
  "/lines": "线路管理",
  "/exits": "落地管理",
  "/nodes": "节点管理",
  "/forwards": "转发管理",
  "/subscriptions": "订阅管理",
  "/subscriptions/rules": "规则管理",
  "/subscriptions/policies": "策略管理",
  "/subscriptions/sets": "规则集",
  "/subscriptions/templates": "配置模板",
  "/latency": "延迟分析",
  "/logs": "操作日志",
  "/settings": "系统设置",
}

export function AdminLayout() {
  const { storageError, loaded } = useNetwork()
  const [attempt, setAttempt] = useState(0)
  useEffect(startNetwork, [attempt])
  const { pathname } = useLocation()
  const title = ROUTE_TITLES[pathname] ?? "控制台概览"
  useEffect(() => {
    window.scrollTo(0, 0)
  }, [pathname])

  useGlobalLoading(!loaded && !storageError, "正在读取配置", { opaque: true })

  if (!loaded) {
    if (storageError) {
      return (
        <PageLoadError
          fullscreen
          message={storageError}
          onRetry={() => setAttempt((n) => n + 1)}
        />
      )
    }
    return <div className="min-h-svh bg-background" />
  }

  return (
    <SidebarProvider
      style={
        {
          "--sidebar-width": "calc(var(--spacing) * 62)",
          "--header-height": "calc(var(--spacing) * 12)",
        } as CSSProperties
      }
    >
      <AppSidebar variant="inset" />
      <SidebarInset className="min-w-0">
        <SiteHeader title={title} />
        {!/^\/dashboard\/*$/i.test(pathname) && <PendingLines />}
        {storageError && (
          <p role="alert" className="px-5 pt-4 text-sm text-destructive">
            {storageError}
          </p>
        )}
        <div className="flex flex-1 flex-col">
          <div className="@container/main flex flex-1 flex-col gap-2">
            <Suspense fallback={<GlobalLoadingFallback label="正在加载页面" />}>
              <Outlet />
            </Suspense>
          </div>
        </div>
      </SidebarInset>
    </SidebarProvider>
  )
}
