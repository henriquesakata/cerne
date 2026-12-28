import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, render } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Markdown, { BaseRefsContext } from './Markdown'
import { I18nProvider } from './i18n'
import type { BaseRefs } from './api'

const refs: BaseRefs = {
  'plat:N-0136': { title: 'Use the mask input', state: 'active', in_force: true },
  'plat:D-0002': { title: 'Old choice', state: 'superseded', in_force: false },
}

afterEach(() => {
  cleanup()
  localStorage.clear()
})

function show(md: string, value: BaseRefs | undefined = refs) {
  localStorage.setItem('cerne-lang', 'en')
  const { container } = render(
    <I18nProvider>
      <BaseRefsContext.Provider value={value}>
        <Markdown knownIds={new Set(['N-0136'])}>{md}</Markdown>
      </BaseRefsContext.Provider>
    </I18nProvider>,
  )
  return { container, cited: [...container.querySelectorAll('.wikilink-base')] }
}

describe('a wiki-link to a rule of a linked base (F-0766)', () => {
  // F-0766 crit. 2
  it('shows the title and the full id, never a link to the local note', () => {
    const { container, cited } = show('see [[plat:N-0136]], [[plat:n-0136|the mask]] and [[plat:D-0002]]')
    expect(cited.map((c) => c.textContent)).toEqual([
      'Use the mask input (plat:N-0136)',
      'the mask (plat:N-0136)',
      'Old choice (plat:D-0002, no longer in force)',
    ])
    expect(cited[0]).toHaveAttribute('title', 'Read it with: cerne show plat:N-0136')
    expect(container.querySelector('a')).toBeNull()
  })

  // F-0766 crit. 2
  it('shows the full id, and does not say the base has it, without a copy', () => {
    const { container, cited } = show('[[plat:N-0136]] [[far:N-0001|the alias]]', {})
    expect(cited.map((c) => c.textContent)).toEqual(['plat:N-0136', 'the alias (far:N-0001)'])
    expect(cited[0]).toHaveAttribute('title', 'Not in the local copy of base plat')
    expect(container.querySelector('a')).toBeNull()
  })

  // F-0766 crit. 1
  it('leaves reserved names and code alone', () => {
    const { container, cited } = show('[[cerne:N-0136]] `[[plat:N-0136]]`')
    expect(cited).toHaveLength(0)
    expect(container.textContent).toContain('[[cerne:N-0136]]')
  })
})
