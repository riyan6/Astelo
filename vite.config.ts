import { existsSync, readFileSync } from "node:fs"
import path from "node:path"
import { parseEnv } from "node:util"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig, loadEnv } from "vite"
import { panelOrigin, remotePanel } from "./dev/remote-panel.ts"

function developmentPanelOrigin() {
  const file = path.join(import.meta.dirname, ".env.dev")
  // BASE_URL 只取自这个本地文件；不要与 Vite 的静态资源基路径或其他工具的环境变量混用。
  if (existsSync(file)) return panelOrigin(parseEnv(readFileSync(file, "utf8")).BASE_URL)
  return panelOrigin(loadEnv("development", import.meta.dirname, "ASTELO_").ASTELO_DEV_API_ORIGIN)
}

export default defineConfig(({ command, mode, isPreview }) => {
  const origin = command === "serve" && mode === "development" && !isPreview
    ? developmentPanelOrigin()
    : ""
  return {
    plugins: [react(), tailwindcss(), origin ? remotePanel(origin) : false],
    define: { "import.meta.env.ASTELO_PUBLIC_LINK_ORIGIN": JSON.stringify(origin) },
    resolve: { alias: { "@": path.resolve(import.meta.dirname, "./src") } },
  }
})
