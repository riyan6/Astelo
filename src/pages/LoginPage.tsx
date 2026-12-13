import { GalleryVerticalEndIcon } from "lucide-react"
import { Link } from "react-router-dom"

import { LoginForm } from "@/components/login-form"
import { ThemeSwitcher } from "@/components/theme-switcher"

export function LoginPage() {
  return (
    <div className="relative flex min-h-svh flex-col items-center justify-center gap-6 bg-muted px-6 py-14 md:px-10">
      <ThemeSwitcher className="absolute top-4 right-4 hover:bg-background" />
      <div className="flex w-full max-w-sm flex-col gap-6">
        <Link to="/login" className="flex items-center gap-2 self-center font-medium">
          <div className="flex size-6 items-center justify-center rounded-md bg-primary text-primary-foreground">
            <GalleryVerticalEndIcon className="size-4" />
          </div>
          Astelo
        </Link>
        <LoginForm />
      </div>
    </div>
  )
}
