import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { render } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import { localIds, RESERVED } from './baseIds'
import Lessons from './Lessons'
import { I18nProvider } from './i18n'

describe('an id with a base name is not this project\'s (F-0766)', () => {
  const rx = localIds(/\bN-\d{4,}\b/g)

  // F-0766 crit. 1
  it('leaves plat:N-0001 and keeps the meaning of the rest', () => {
    expect('plat:N-0001 plat:ops:N-0002 [[http:N-0003]] Ver:plat:N-0004'.match(rx)).toBeNull()
    expect('Ver:N-0001 regra: N-0002 (N-0003) wiki:N-0004 cerne:N-0005 https://h/N-0006 N-0007'.match(rx)).toHaveLength(7)
  })

  // F-0766 crit. 1: the Go reader reads the same table (domain/basecite_test.go).
  const table: { reserved: string[]; texts: { text: string; local: string }[] } = JSON.parse(
    readFileSync(resolve(__dirname, '../../internal/domain/testdata/basecites.json'), 'utf-8'),
  )
  it('reserves the same words', () => expect(RESERVED).toEqual(table.reserved))
  it.each(table.texts)('agrees with the Go reader on $text', ({ text, local }) => {
    expect((text.match(localIds(/\b(?:RB|[FDN])-\d{4}/g)) ?? []).join(' ')).toBe(local)
  })

  // F-0766 crit. 1: the lessons page links no card of a base.
  it('a lessons page autolinks only this project\'s cards', () => {
    const { container } = render(
      <I18nProvider>
        <Lessons>{'see F-0001 and plat:F-0002'}</Lessons>
      </I18nProvider>,
    )
    expect([...container.querySelectorAll('a.wikilink')].map((a) => a.textContent)).toEqual(['F-0001'])
    expect(container.textContent).toContain('plat:F-0002')
  })

  // A long run with no colon must not freeze the tab (N-0076): the runner's
  // own test timeout is what fails a catastrophic backtrack.
  it('reads a long name with no colon', () => {
    expect(('a-'.repeat(2000) + 'N-0001').match(rx)).toEqual(['N-0001'])
  })
})
