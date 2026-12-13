import { Link, useLocation } from "react-router-dom"

import {
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar"

export function NavMain({
  label,
  items,
}: {
  label?: string
  items: { title: string; url: string; icon: React.ReactNode; count?: number }[]
}) {
  const { pathname } = useLocation()
  const { setOpenMobile } = useSidebar()

  return (
    <SidebarGroup className="py-1">
      {label && <SidebarGroupLabel>{label}</SidebarGroupLabel>}
      <SidebarGroupContent>
        <SidebarMenu>
          {items.map(({ title, icon, url, count }) => (
            <SidebarMenuItem key={url}>
              <SidebarMenuButton
                className="h-9 gap-2.5"
                isActive={pathname === url}
                render={
                  <Link
                    to={url}
                    aria-current={pathname === url ? "page" : undefined}
                    onClick={() => setOpenMobile(false)}
                  />
                }
              >
                {icon}
                <span>{title}</span>
                {count !== undefined && (
                  <span className="ml-auto text-xs font-normal text-muted-foreground tabular-nums">
                    {count}
                  </span>
                )}
              </SidebarMenuButton>
            </SidebarMenuItem>
          ))}
        </SidebarMenu>
      </SidebarGroupContent>
    </SidebarGroup>
  )
}
