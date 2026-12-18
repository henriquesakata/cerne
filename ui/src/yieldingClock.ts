import { beforeEach, vi } from 'vitest'

// yieldingClock runs every test of the calling file on a clock that jumps
// 10 ms per read. React's Scheduler then yields after each commit, as on a
// loaded runner, so passive effects and async renders land in a later task
// (N-0207 erratum, B-0133, B-0134). A read that waits for neither the data nor
// the effect then fails every run, not one loaded CI run in ten. Call it once,
// at the top level of a test file.
export function yieldingClock() {
  beforeEach(() => {
    let now = performance.now()
    const clock = vi.spyOn(performance, 'now').mockImplementation(() => (now += 10))
    return () => clock.mockRestore()
  })
}
