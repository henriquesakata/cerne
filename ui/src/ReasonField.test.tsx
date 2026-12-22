import { useState } from 'react'
import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import ReasonField, { EMPTY_REASON, reasonOf, type ReasonValue } from './ReasonField'

const OPTIONS = [
  'Adiar o desenvolvimento',
  'Rever a spec antes de começar',
  'Falta uma decisão ou informação',
  'Depende de outro card ou entrega',
  'Aprovado por engano',
]

function Harness({ options = OPTIONS, showMissing = false }: { options?: string[]; showMissing?: boolean }) {
  const [value, setValue] = useState<ReasonValue>(EMPTY_REASON)
  return <ReasonField options={options} value={value} onChange={setValue} showMissing={showMissing} />
}

afterEach(cleanup)

const radios = () => screen.queryAllByRole('radio') as HTMLInputElement[]

describe('ReasonField (F-0713)', () => {
  // F-0713 crit. 2
  it('oferece as seis opções na ordem, de escolha única, nenhuma marcada', () => {
    render(<Harness />)
    expect(radios().map((r) => r.closest('label')!.textContent!.trim())).toEqual([...OPTIONS, 'Outro'])
    expect(radios().filter((r) => r.checked)).toHaveLength(0)
    fireEvent.click(screen.getByLabelText('Aprovado por engano'))
    fireEvent.click(screen.getByLabelText('Outro'))
    expect(radios().filter((r) => r.checked)).toEqual([screen.getByLabelText('Outro')])
  })

  // F-0713 crit. 3
  it('o texto é detalhe opcional nas opções prontas e obrigatório em Outro', () => {
    render(<Harness />)
    expect(screen.getByRole('textbox', { name: 'Detalhe (opcional)' })).not.toHaveAttribute('aria-required', 'true')
    fireEvent.click(screen.getByLabelText('Outro'))
    expect(screen.getByRole('textbox', { name: 'Motivo (obrigatório)' })).toHaveAttribute('aria-required', 'true')
  })

  // F-0713 crit. 3, 7
  it('sem opções, só o campo obrigatório', () => {
    render(<Harness options={[]} />)
    expect(radios()).toHaveLength(0)
    expect(screen.getByRole('textbox', { name: 'Motivo (obrigatório)' })).toHaveAttribute('aria-required', 'true')
  })

  // F-0713 crit. 4
  it('monta a razão: a opção, com detalhe se houver; em Outro e sem opções, só o texto', () => {
    expect(reasonOf(OPTIONS, { pick: 0, text: '  ' })).toEqual({ reason: 'Adiar o desenvolvimento' })
    expect(reasonOf(OPTIONS, { pick: 3, text: ' F-0712 ' })).toEqual({ reason: 'Depende de outro card ou entrega: F-0712' })
    expect(reasonOf(OPTIONS, { pick: 5, text: ' outra coisa ' })).toEqual({ reason: 'outra coisa' })
    expect(reasonOf([], { pick: null, text: ' bug ' })).toEqual({ reason: 'bug' })
  })

  // F-0713 crit. 5
  it('diz o que falta: a opção, ou o texto em Outro e sem opções', () => {
    expect(reasonOf(OPTIONS, { pick: null, text: 'x' })).toEqual({ missing: 'option' })
    expect(reasonOf(OPTIONS, { pick: 5, text: '  ' })).toEqual({ missing: 'text' })
    expect(reasonOf([], EMPTY_REASON)).toEqual({ missing: 'text' })

    render(<Harness showMissing />)
    expect(screen.getByRole('alert')).toHaveTextContent('Escolha um motivo.')
    fireEvent.click(screen.getByLabelText('Outro'))
    expect(screen.getByRole('alert')).toHaveTextContent('Escreva o motivo.')
    expect(screen.getByRole('textbox')).toHaveAttribute('aria-invalid', 'true')
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'porque sim' } })
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  // F-0713 crit. 10
  it('o grupo de opções e o campo têm nome acessível, e o erro descreve o que falta', () => {
    render(<Harness showMissing />)
    const group = screen.getByRole('group', { name: 'Motivo' })
    expect(group).toHaveAccessibleDescription('Escolha um motivo.')
    for (const name of [...OPTIONS, 'Outro']) expect(screen.getByRole('radio', { name })).toBeInTheDocument()
    fireEvent.click(screen.getByLabelText('Outro'))
    expect(screen.getByRole('textbox')).toHaveAccessibleDescription('Escreva o motivo.')
  })
})
