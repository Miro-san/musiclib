import { useEffect, useState } from 'react'

export type Route = { name: 'list' } | { name: 'detail'; id: string }

export function parseRoute(pathname: string): Route {
  const match = /^\/items\/([^/]+)\/?$/.exec(pathname)
  if (match) {
    return { name: 'detail', id: decodeURIComponent(match[1]) }
  }
  return { name: 'list' }
}

export function useRoute(): { route: Route; navigate: (to: string) => void } {
  const [pathname, setPathname] = useState(() => window.location.pathname)

  useEffect(() => {
    const onPop = () => setPathname(window.location.pathname)
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])

  const navigate = (to: string) => {
    if (to !== window.location.pathname) {
      window.history.pushState({}, '', to)
    }
    setPathname(to)
  }

  return { route: parseRoute(pathname), navigate }
}
