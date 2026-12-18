import { afterEach } from 'vitest'
import { cleanup, configure } from '@testing-library/react'

// findBy*/waitFor give up after 1 s by default. On a loaded machine — parallel
// agents, a Go suite alongside — a render can take longer, and the suite
// flaked: 2 of 10 loaded runs, each a findByText at ~1.1 s (F-0491 review).
// 3 s stays under vitest's 5 s test timeout and costs nothing on a pass.
configure({ asyncUtilTimeout: 3000 })

// B-0126: React's scheduler runs queued work on a setImmediate. When a file's
// last test leaves work queued, that immediate fires after vitest has torn the
// jsdom environment down, and react-dom throws "window is not defined" as an
// unhandled error, blamed on whichever file ran last on that worker
// (Settings.pin, then SettingsMirror on CI). Unmount and let one immediate run
// after every test, in every file, while window still exists.
afterEach(async () => {
  cleanup()
  await new Promise((resolve) => setImmediate(resolve))
})
