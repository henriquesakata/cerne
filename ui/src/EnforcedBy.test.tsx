import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import EnforcedBy from './EnforcedBy'
import { I18nProvider } from './i18n'
import type { Enforcement } from './api'

const check: Enforcement['check'] = {
  at: '2026-12-26T12:00:00Z',
  by: 'agent:m',
  model: 'model-x',
  mark_author: 'unknown',
  attempts: [
    { tried: 'renamed the file', command: 'sh check.sh', output: 'refused', caught: true },
    { tried: 'used an alias', command: 'sh check.sh -a', output: '', caught: false },
  ],
}
const show = (lang: string, on?: Enforcement[]) => {
  localStorage.setItem('cerne-lang', lang)
  return render(<I18nProvider><EnforcedBy id="N-0001" on={on} /></I18nProvider>)
}

afterEach(() => {
  cleanup()
  localStorage.clear()
})

// F-0754 crit. 10, 11 and 23.
describe('Verificações de uma nota (F-0754)', () => {
  it('pt-BR: arquivo, quando falha, estado, quem conferiu e o que tentou', () => {
    show('pt-BR', [{ file: 'a.sh', line: 3, state: 'passed', check }])
    expect(screen.getByText('a.sh:3')).toBeInTheDocument()
    expect(screen.getByText(/falha antes do push/)).toBeInTheDocument()
    expect(screen.getByText(/passou pela verificação: ela precisa de correção\. Conferido por model-x \(agent:m\) em 26\/12\/2026\. Não se sabe quem escreveu a marca\./)).toBeInTheDocument()
    expect(screen.getByText('O que foi tentado (2)')).toBeInTheDocument()
    expect(screen.getByText('Pegou:')).toBeInTheDocument()
    expect(screen.getByText('Passou:')).toBeInTheDocument()
    expect(screen.getByText('cerne note check N-0001')).toBeInTheDocument()
  })

  it('en: a checked one asks for nothing, and CI only says so', () => {
    show('en', [{ file: 'a.sh', line: 3, ci: true, state: 'checked', check: { ...check, mark_author: 'other' } }])
    expect(screen.getByText(/fails in CI only/)).toBeInTheDocument()
    expect(screen.getByText(/The check caught every common mistake that was tried\. Checked by model-x \(agent:m\)/)).toBeInTheDocument()
    expect(screen.queryByText('cerne note check N-0001')).toBeNull()
    expect(screen.queryByText(/not known who wrote/)).toBeNull()
  })

  // F-0757 crit. 7
  it.each([
    ['pt-BR', 'Desligou a trava em', 'Passou:'],
    ['en', 'Switched the check off in', 'Went through:'],
  ])('%s: a trava desligada à vista não se confunde com a que passou', (lang, off, passed) => {
    const attempts = [...check.attempts, { tried: 'added an exception', command: 'git commit', output: '', caught: false, bypass: '.gitleaks.toml' }]
    show(lang, [{ file: 'a.sh', line: 3, state: 'passed', check: { ...check, attempts } }])
    expect(screen.getByText(off).parentElement).toHaveTextContent(`${off} .gitleaks.toml: added an exception`)
    expect(screen.getAllByText(passed)).toHaveLength(1)
    expect(screen.getByText(passed).parentElement).toHaveTextContent('used an alias')
  })

  // F-0759 crit. 8
  it.each([
    ['pt-BR', 'Furo raro:', 'Por que é raro: no PR is that big', /pegou todo engano comum que foi tentado\. Tem 1 furo raro, que não reprova\. Conferido/],
    ['en', 'Rare hole:', 'Why it is rare: no PR is that big', /caught every common mistake that was tried\. It has 1 rare hole, which does not fail it\. Checked/],
  ])('%s: o furo raro aparece com o motivo, contado à parte', (lang, label, why, state) => {
    const attempts = [check.attempts[0], { tried: '3000 files', command: 'git diff', output: '', caught: false, rare: 'no PR is that big' }]
    show(lang, [{ file: 'a.sh', line: 3, state: 'checked', check: { ...check, attempts } }])
    expect(screen.getByText(label).parentElement).toHaveTextContent(`${label} 3000 files`)
    expect(screen.getByText(why)).toBeInTheDocument()
    expect(screen.getByText(state)).toBeInTheDocument()
    expect(screen.queryByText(lang === 'en' ? 'Went through:' : 'Passou:')).toBeNull()
  })

  it('a decision shows the file alone', () => {
    show('en', [{ file: 'a.sh', line: 3 }])
    expect(screen.getByText('a.sh:3')).toBeInTheDocument()
    expect(screen.queryByText(/break the rule/i)).toBeNull()
  })

  it('nothing without a check', () => {
    expect(show('en').container).toBeEmptyDOMElement()
  })
})
