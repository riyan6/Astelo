import { lazy, Suspense } from "react"
import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom"

import { AdminLayout } from "@/components/admin-layout"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"
import { LoginPage } from "@/pages/LoginPage"

const DashboardPage = lazy(() =>
  import("@/pages/DashboardPage").then((mod) => ({ default: mod.DashboardPage }))
)
const LinesPage = lazy(() => import("@/pages/LinesPage").then((mod) => ({ default: mod.LinesPage })))

const ExitsPage = lazy(() => import("@/pages/ExitsPage").then((mod) => ({ default: mod.ExitsPage })))

const ForwardsPage = lazy(() =>
  import("@/pages/ForwardsPage").then((mod) => ({ default: mod.ForwardsPage }))
)

const LatencyPage = lazy(() => import("@/pages/LatencyPage"))

const LogsPage = lazy(() => import("@/pages/LogsPage").then((mod) => ({ default: mod.LogsPage })))

const SettingsPage = lazy(() =>
  import("@/pages/SettingsPage").then((mod) => ({ default: mod.SettingsPage }))
)

const ProxyNodesPage = lazy(() => import("@/pages/ProxyNodesPage"))
const SubscriptionsPage = lazy(() => import("@/pages/SubscriptionsPage"))

export function App() {
  return (
    <TooltipProvider>
      <BrowserRouter>
        <Suspense
          fallback={
            <div className="flex min-h-svh items-center justify-center text-sm text-muted-foreground">
              加载中...
            </div>
          }
        >
          <Routes>
            <Route path="/" element={<Navigate to="/login" replace />} />
            <Route path="/login" element={<LoginPage />} />
            <Route element={<AdminLayout />}>
              <Route path="/dashboard" element={<DashboardPage />} />
              <Route path="/lines" element={<LinesPage />} />
              <Route path="/exits" element={<ExitsPage />} />
              <Route path="/nodes" element={<ProxyNodesPage />} />
              <Route path="/forwards" element={<ForwardsPage />} />
              <Route path="/subscriptions" element={<SubscriptionsPage key="subscriptions" section="subscriptions" />} />
              <Route path="/subscriptions/rules" element={<SubscriptionsPage key="rules" section="rules" />} />
              <Route path="/subscriptions/policies" element={<SubscriptionsPage key="policies" section="policies" />} />
              <Route path="/subscriptions/sets" element={<SubscriptionsPage key="sets" section="sets" />} />
              <Route path="/subscriptions/templates" element={<SubscriptionsPage key="templates" section="templates" />} />
              <Route path="/latency" element={<LatencyPage />} />
              <Route path="/logs" element={<LogsPage />} />
              <Route path="/settings" element={<SettingsPage />} />
            </Route>
            <Route path="*" element={<Navigate to="/login" replace />} />
          </Routes>
        </Suspense>
      </BrowserRouter>
      <Toaster position="top-center" duration={2200} />
    </TooltipProvider>
  )
}

export default App
