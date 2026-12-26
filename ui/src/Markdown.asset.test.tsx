import { afterEach, describe, expect, it } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import Markdown from './Markdown'

afterEach(cleanup)

const img = (c: HTMLElement) => c.querySelector('img')!

describe('project images (F-0760)', () => {
  // F-0760 crit. 3
  it('points a ../assets/ or ../../assets/ src at the project route', () => {
    for (const src of ['../assets/a.png', '../../assets/a.png']) {
      const { container, unmount } = render(<Markdown>{`![mapa](${src})`}</Markdown>)
      expect(img(container).getAttribute('src')).toMatch(/^\/api\/projects\/[^/]*\/assets\/a\.png$/)
      unmount()
    }
  })

  // F-0760 crit. 4: the image keeps to the column and opens in a new tab, by
  // click or keyboard (a link).
  it('wraps the image in a link to the file in a new tab', () => {
    const { container } = render(<Markdown>{'![mapa](../assets/a.png)'}</Markdown>)
    const link = screen.getByRole('link', { name: 'mapa' })
    expect(link).toHaveAttribute('href', img(container).getAttribute('src'))
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noreferrer')
    expect(img(container)).toHaveClass('md-img')
  })

  // F-0760 crit. 4
  it('adds no link to an image already inside one', () => {
    const { container } = render(<Markdown>{'[![mapa](../assets/a.png)](https://example.com)'}</Markdown>)
    expect(container.querySelectorAll('a')).toHaveLength(1)
    expect(img(container).closest('a')).toHaveAttribute('href', 'https://example.com')
  })

  // F-0760 crit. 5
  it('shows the alt text and the missing file name when the image does not load', () => {
    const { container, rerender } = render(<Markdown>{'![mapa da rede](../assets/gone.png)'}</Markdown>)
    fireEvent.error(img(container))
    expect(container.querySelector('img')).toBeNull()
    expect(container).toHaveTextContent('mapa da rede')
    expect(container).toHaveTextContent('Imagem não encontrada: gone.png')
    // another file in its place is tried again
    rerender(<Markdown>{'![mapa](../assets/other.png)'}</Markdown>)
    expect(img(container)).not.toBeNull()
  })

  // F-0760 crit. 5
  it('leaves http and other paths as they were', () => {
    for (const src of ['https://example.com/a.png', 'img/a.png', '../assets/sub/a.png', '../../../assets/a.png']) {
      const { container, unmount } = render(<Markdown>{`![x](${src})`}</Markdown>)
      expect(img(container)).toHaveAttribute('src', src)
      expect(container.querySelector('a')).toBeNull()
      unmount()
    }
  })
})
