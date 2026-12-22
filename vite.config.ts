import path from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig, loadEnv } from "vite"
import { panelOrigin, remotePanel } from "./dev/remote-panel.ts"

export default defineConfig(({ command, mode, isPreview }) => {
  const origin = command === "serve" && mode === "development" && !isPreview
    ? panelOrigin(loadEnv(mode, import.meta.dirname, "ASTELO_").ASTELO_DEV_API_ORIGIN)
    : ""
  return {
    plugins: [react(), tailwindcss(), origin ? remotePanel(origin) : false],
    define: { "import.meta.env.ASTELO_PUBLIC_LINK_ORIGIN": JSON.stringify(origin) },
    resolve: { alias: { "@": path.resolve(import.meta.dirname, "./src") } },
  }
})
