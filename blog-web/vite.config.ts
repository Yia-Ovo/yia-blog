import { defineConfig, loadEnv, type ProxyOptions } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), '')
  const target = env.API_PROXY_TARGET || 'http://127.0.0.1:8081'
  const proxy: Record<string, ProxyOptions> = { '/api': {
    target,
    changeOrigin: true,
    // 显式连接远程后端的开发预览使用其固定来源，JWT 与业务权限仍由后端验证。
    configure: proxyServer => proxyServer.on('proxyReq', (request, original) => {
      if (env.API_PROXY_TARGET && original.headers.origin) request.setHeader('Origin', new URL(target).origin)
    }),
  } }
  return {
    plugins: [react()],
    server: { port: 5173, strictPort: true, proxy },
    preview: { port: 4173, strictPort: true, proxy },
  }
})
