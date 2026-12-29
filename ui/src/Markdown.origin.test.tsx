import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, render } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Markdown from './Markdown'
import { I18nProvider } from './i18n'

afterEach(() => {
  cleanup()
  localStorage.clear()
})

// F-0791 crit. 9
describe('an id of the project a promoted note came from', () => {
  it('is never a link and its tooltip says whose it is', () => {
    localStorage.setItem('cerne-lang', 'en')
    const { container } = render(
      <I18nProvider>
        <Markdown knownIds={new Set(['N-0006'])}>
          {'origin:N-0006, [[origin:F-0009]], [[origin:D-0001|why]], origin:outra:N-0001, [[plat:origin:N-0002]] and `origin:N-0003`'}
        </Markdown>
      </I18nProvider>,
    )
    const marked = [...container.querySelectorAll('.wikilink-base')]
    expect(marked.map((m) => m.textContent)).toEqual(['origin:N-0006', 'origin:F-0009', 'why', 'origin:outra:N-0001', 'plat:origin:N-0002'])
    for (const m of marked) expect(m).toHaveAttribute('title', 'An id of the project this note came from, not of this one')
    expect(container.querySelector('a')).toBeNull()
    expect(container.textContent).not.toContain('[[')
  })
})
