import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'

import App from './App'
import './index.css'
import { IS_MOCK_ENABLED } from './lib/env'

async function enableMocking(): Promise<void> {
  if (!IS_MOCK_ENABLED) return
  const { worker } = await import('./mocks/browser')
  await worker.start({
    serviceWorker: { url: '/mockServiceWorker.js' },
    onUnhandledRequest: 'bypass',
  })
}

async function bootstrap(): Promise<void> {
  try {
    await enableMocking()
  } catch (error) {
    // Mock 启动失败不应阻塞页面渲染（此时请求会走真实后端 / Vite 代理）
    console.error('[mock] MSW 启动失败，将直接请求真实接口', error)
  }

  const container = document.getElementById('root')
  if (!container) {
    throw new Error('找不到 #root 挂载节点')
  }
  createRoot(container).render(
    <StrictMode>
      <App />
    </StrictMode>,
  )
}

void bootstrap()
