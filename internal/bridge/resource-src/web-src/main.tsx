// latchadmin page. The client script pushes state, notices, warning cards and results; the page sends actions back
// ("latchadmin:page"). Built by build.mjs into web/app.js.
import { createRoot } from 'react-dom/client'
import { inGame, listen, send } from './bridge'
import { App } from './components/App'
import { Boundary } from './components/ui'
import { runDemo } from './demo'

listen()
createRoot(document.getElementById('root')!).render(
  <Boundary part="page">
    <App />
  </Boundary>,
)
send('ready')

// Opened in a normal browser: sample data, see demo.ts
if (!inGame) runDemo()
