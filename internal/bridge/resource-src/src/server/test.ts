// The entry of internal/bridge/testdata/server.test.js: the resource plus the hook the Node harnesses use to reach
// inside (internal/bridge/testdata/harness.js, internal/web/testdata/resource.js). It is never embedded or installed.
import { internals } from './main'

const G = globalThis as unknown as Record<string, unknown>
if (G.__latchadminTest === true) G.__latchadmin = internals()
