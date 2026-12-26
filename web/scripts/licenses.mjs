import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const webDir = join(dirname(fileURLToPath(import.meta.url)), '..')
const pkg = JSON.parse(readFileSync(join(webDir, 'package.json'), 'utf8'))
const lock = JSON.parse(readFileSync(join(webDir, 'package-lock.json'), 'utf8'))

const direct = [...Object.keys(pkg.dependencies || {}), ...Object.keys(pkg.devDependencies || {})].sort()
console.log('## Direct dependencies')
for (const name of direct) {
  const meta = JSON.parse(readFileSync(join(webDir, 'node_modules', name, 'package.json'), 'utf8'))
  const scope = pkg.dependencies?.[name] ? 'runtime' : 'build/test-only'
  console.log(`- ${name} ${meta.version} — ${meta.license || 'UNKNOWN'} (${scope})`)
}

const summary = {}
let count = 0
for (const [key, entry] of Object.entries(lock.packages || {})) {
  if (!key.startsWith('node_modules/')) continue
  count++
  const license = entry.license || 'UNKNOWN'
  summary[license] = (summary[license] || 0) + 1
}
console.log(`\n## Lockfile summary (${count} packages)`)
console.log(JSON.stringify(summary, null, 2))
