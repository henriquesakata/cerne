import { afterEach, describe, expect, it } from 'vitest'
import { renderHook } from '@testing-library/react'
import { readFileSync } from 'node:fs'
import { I18nProvider, useT, type Lang } from './i18n'

// F-0543: the Backlog tab is now "Brainstorming"; the kanban column of the
// candidate state keeps "Backlog".
function tr(lang: Lang) {
  localStorage.setItem('cerne-lang', lang)
  return renderHook(() => useT(), { wrapper: I18nProvider }).result.current.t
}

afterEach(() => localStorage.clear())

describe('aba Brainstorming (F-0543)', () => {
  // F-0543 crit. 1
  it.each(['pt-BR', 'en'] as const)('F-0543 crit. 1: o rótulo da aba é Brainstorming (%s)', (lang) => {
    expect(tr(lang).nav.backlog).toBe('Brainstorming')
  })

  // F-0543 crit. 2

  it.each(['pt-BR', 'en'] as const)('F-0543 crit. 2: os textos que apontam para a aba usam o nome novo (%s)', (lang) => {
    const t = tr(lang)
    const pointers = [
      t.kanban.backlogColumnOpen,
      t.kanban.backlogColumnEmpty,
      t.ideas.promotedNotice,
      t.ideas.openBacklog,
      t.feature.backToBacklog,
    ]
    for (const s of pointers) {
      expect(s).toContain('Brainstorming')
      expect(s).not.toContain('Backlog')
    }
  })

  // F-0543 crit. 3

  it.each(['pt-BR', 'en'] as const)('F-0543 crit. 3: a coluna do kanban continua Backlog (%s)', (lang) => {
    expect(tr(lang).kanban.backlogColumn).toBe('Backlog')
  })

  // F-0543 crit. 2

  it('F-0543 crit. 2: a aba nomeada em inglês não leva artigo', () => {
    expect(tr('en').ideas.openBacklog).toBe('Open Brainstorming')
  })

  // F-0543 crit. 4

  it('F-0543 crit. 4: a rota #/backlog continua abrindo a aba', () => {
    expect(readFileSync("src/App.tsx", 'utf8')).toContain('#/backlog')
    expect(readFileSync("src/Nav.tsx", 'utf8')).toContain('#/backlog')
  })
})
