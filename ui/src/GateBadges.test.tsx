import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import GateBadges from './GateBadges'
import { I18nProvider } from './i18n'

afterEach(() => {
  cleanup()
  localStorage.clear()
})

// F-0810 crit. 12: o card aprovado pela revisão tem um selo próprio, diferente
// do da aprovação automática, com o arquivo da rodada no hover.
describe('GateBadges — aprovação pela revisão (F-0810)', () => {
  for (const [lang, review, auto] of [
    ['pt-BR', 'Aprovada pela revisão da spec', 'Aprovada sem revisão humana'],
    ['en', 'Approved by the spec review', 'Approved without human review'],
  ] as const) {
    it(`${lang}: o selo, o arquivo da rodada e nenhum selo de automático`, () => {
      localStorage.setItem('cerne-lang', lang)
      render(
        <I18nProvider>
          <GateBadges feature={{ state: 'approved', approved_via: 'review', approved_review: 'spec-review-1.md' }} />
        </I18nProvider>,
      )
      expect(screen.getByText(review)).toHaveAttribute('title', 'spec-review-1.md')
      expect(screen.queryByText(auto)).toBeNull()
    })
  }
})
