// Builds the latchadmin resource into ../resource/, which LatchAdmin embeds (internal/bridge, go:embed) and installs
// into each server's resources/latchadmin. The folder is cleared first, so files of an older layout never linger:
//   package.json      managed manifest (mafiahub serverScripts / clientScripts / files / exports)
//   dist/server.js    Node, CommonJS
//   dist/client.js    browser IIFE for the game client
//   web/index.html, web/app.js (React page, minified), web/style.css, web/fonts/*
//   types/latchadmin.d.ts  declarations of the events and exports, for other resources' developers (not loaded)
// It also writes ../testdata/server.test.js: dist/server.js with the test hook the Node harness needs, which the
// resource that ships doesn't carry.
import { build } from 'esbuild'
import { copyFileSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
const out = join(here, '..', 'resource')
const { version } = JSON.parse(readFileSync(join(here, 'package.json'), 'utf8'))

rmSync(out, { recursive: true, force: true })
mkdirSync(join(out, 'dist'), { recursive: true })
mkdirSync(join(out, 'web', 'fonts'), { recursive: true })
mkdirSync(join(out, 'types'), { recursive: true })

const common = { bundle: true, logLevel: 'warning', legalComments: 'none', charset: 'utf8', absWorkingDir: here }

const server = { ...common, platform: 'node', target: 'node22', format: 'cjs', define: { __VERSION__: JSON.stringify(version) } }
await build({ ...server, entryPoints: ['src/server/index.ts'], outfile: join(out, 'dist', 'server.js') })
// The same script with the hook the Node harnesses reach inside through (src/server/test.ts). It's only for
// internal/bridge/testdata/harness.js and internal/web's TestRealResource; it isn't embedded or installed.
const testBuild = join(here, '..', 'testdata', 'server.test.js')
await build({ ...server, entryPoints: ['src/server/test.ts'], outfile: testBuild })
for (const word of ['__latchadmin', 'internals', 'setClock', 'resetLimits'])
  if (readFileSync(join(out, 'dist', 'server.js'), 'utf8').includes(word)) throw new Error(`dist/server.js carries test code (${word})`)
await build({ ...common, entryPoints: ['src/client/main.ts'], outfile: join(out, 'dist', 'client.js'), platform: 'browser', target: 'es2020', format: 'iife' })
await build({
  ...common,
  entryPoints: ['web-src/main.tsx'],
  outfile: join(out, 'web', 'app.js'),
  platform: 'browser',
  target: 'es2020',
  format: 'iife',
  minify: true,
  jsx: 'automatic',
  // React's own license notices stay, at the end of the file
  legalComments: 'eof',
  define: { 'process.env.NODE_ENV': '"production"' },
})

copyFileSync(join(here, 'web-src', 'index.html'), join(out, 'web', 'index.html'))
copyFileSync(join(here, 'web-src', 'style.css'), join(out, 'web', 'style.css'))
const fonts = readdirSync(join(here, 'web-src', 'fonts')).sort()
for (const f of fonts) copyFileSync(join(here, 'web-src', 'fonts', f), join(out, 'web', 'fonts', f))
copyFileSync(join(here, 'types', 'latchadmin.d.ts'), join(out, 'types', 'latchadmin.d.ts'))

// What src/server/api.ts registers; the harness checks the two lists match.
const exportNames = [
  'version',
  'isAdmin',
  'isNoclip',
  'isGodmode',
  'isInvisible',
  'isFrozen',
  'hasPermission',
  'adminOf',
  'admins',
  'permissions',
  'menuKey',
  'caps',
  'weathers',
  'seasons',
  'guardable',
  'queue',
  'queuePosition',
  'setNoclip',
  'setGodmode',
  'setInvisible',
  'freeze',
  'heal',
  'revive',
  'teleport',
  'bring',
  'setWeather',
  'setTime',
  'setSeason',
  'kick',
  'warn',
  'ban',
  'unban',
  'announce',
  'whitelistAdd',
  'whitelistRemove',
  'addGuard',
  'removeGuard',
]

const manifest = {
  name: 'latchadmin',
  version,
  private: true,
  description: 'LatchAdmin in-game notices, admin menu, whitelist and bans. Installed and updated by LatchAdmin; edits here are overwritten.',
  main: 'dist/server.js',
  latchadmin: { managed: true },
  mafiahub: {
    serverScripts: ['dist/server.js'],
    clientScripts: ['dist/client.js'],
    files: ['dist/client.js', 'web/index.html', 'web/app.js', 'web/style.css', ...fonts.map((f) => `web/fonts/${f}`)],
    exports: exportNames,
    errorBehavior: 'continue',
  },
}
writeFileSync(join(out, 'package.json'), JSON.stringify(manifest, null, 2) + '\n')
console.log(`built latchadmin ${version} into ${out}`)
