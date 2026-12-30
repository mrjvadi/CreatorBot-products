import { useEffect, useState } from 'react'
import type { BotStatus } from '../../api'

export function useStatusStream() {
  const [data, setData] = useState<BotStatus>()
  const [disconnected, setDisconnected] = useState(false)

  useEffect(() => {
    const url = new URL('api/status/ws', window.location.href)
    url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:'
    let socket: WebSocket
    let retry: number
    let watchdog: number
    let delay = 1000
    let stopped = false

    function connect() {
      const current = new WebSocket(url)
      socket = current

      function expectSnapshot() {
        window.clearTimeout(watchdog)
        watchdog = window.setTimeout(() => current.close(), 30_000)
      }

      expectSnapshot()
      current.onmessage = (event) => {
        if (stopped) return
        try {
          const snapshot: BotStatus = JSON.parse(event.data)
          setData(snapshot)
          setDisconnected(false)
          delay = 1000
          expectSnapshot()
        } catch {
          current.close()
        }
      }
      current.onclose = () => {
        window.clearTimeout(watchdog)
        if (stopped) return
        setDisconnected(true)
        retry = window.setTimeout(connect, delay)
        delay = Math.min(delay * 2, 30_000)
      }
    }

    connect()
    return () => {
      stopped = true
      window.clearTimeout(retry)
      window.clearTimeout(watchdog)
      socket.close()
    }
  }, [])

  return { data, setData, disconnected }
}
