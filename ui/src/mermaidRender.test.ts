import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderMermaid } from './mermaidRender'

const mermaid = vi.hoisted(() => ({ initialize: vi.fn(), render: vi.fn() }))
vi.mock('mermaid', () => ({ default: mermaid }))

beforeEach(() => {
  mermaid.initialize.mockReset()
  mermaid.render.mockReset().mockResolvedValue({ svg: '<svg></svg>' })
})

describe('renderMermaid (F-0761)', () => {
  // F-0761 crit. 9
  it('sets the strict security level and no error rendering in the code', async () => {
    await renderMermaid('graph TD', 'light')
    expect(mermaid.initialize).toHaveBeenCalledWith({
      startOnLoad: false,
      securityLevel: 'strict',
      suppressErrorRendering: true,
      flowchart: { nodeSpacing: 30, rankSpacing: 30, wrappingWidth: 110 },
      theme: 'default',
    })
  })

  // F-0761 crit. 4
  it('follows the theme', async () => {
    await renderMermaid('graph TD', 'dark')
    expect(mermaid.initialize.mock.calls[0][0].theme).toBe('dark')
  })

  // F-0761 crit. 6
  it('gives every render its own id', async () => {
    const a = await renderMermaid('graph TD', 'light')
    const b = await renderMermaid('graph TD', 'light')
    expect(a.id).not.toBe(b.id)
  })

  // F-0761 crit. 3
  it('leaves no temporary element in the page when the render fails', async () => {
    mermaid.render.mockImplementation(async (id: string) => {
      const tmp = document.createElement('div')
      tmp.id = `d${id}`
      document.body.appendChild(tmp)
      throw new Error('Parse error')
    })
    await expect(renderMermaid('nope', 'light')).rejects.toThrow('Parse error')
    expect(document.body.innerHTML).toBe('')
  })
  // F-0761 crit. 3
  it('tries the library again after a failed download', async () => {
    let fail = true
    vi.resetModules()
    vi.doMock('mermaid', () => {
      if (fail) throw new Error('Failed to fetch dynamically imported module')
      return { default: mermaid }
    })
    const fresh = await import('./mermaidRender')
    await expect(fresh.renderMermaid('graph TD', 'light')).rejects.toThrow()
    fail = false
    await expect(fresh.renderMermaid('graph TD', 'light')).resolves.toMatchObject({ svg: '<svg></svg>' })
  })
})
