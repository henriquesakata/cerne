import type { Theme } from './theme'

let seq = 0
// One import for every caller: vitest hands the real module to a second import()
// of a mocked one that is still in flight. A failed download is not kept: the
// next render asks again.
let library: Promise<typeof import('mermaid')> | undefined

// renderMermaid is the one place that configures and calls mermaid (F-0761), so
// theme and security cannot differ between the .mmd viewer and a document's
// block. The library is imported here, on demand. 'strict' is set rather than
// inherited: the text can come from someone else, and mermaid keeps
// securityLevel out of reach of an %%{init}%% directive.
export async function renderMermaid(source: string, theme: Theme): Promise<{ id: string; svg: string }> {
  const mermaid = (
    await (library ??= import('mermaid').catch((e: unknown) => {
      library = undefined
      throw e
    }))
  ).default
  const id = `mermaid-${seq++}`
  mermaid.initialize({
    startOnLoad: false,
    securityLevel: 'strict',
    suppressErrorRendering: true,
    // Closer nodes and wrapped labels: a wide flowchart shrinks to the column,
    // and at mermaid's own spacing its text gets too small to read there.
    flowchart: { nodeSpacing: 30, rankSpacing: 30, wrappingWidth: 110 },
    theme: theme === 'dark' ? 'dark' : 'default',
  })
  try {
    const { svg } = await mermaid.render(id, source)
    return { id, svg }
  } finally {
    document.getElementById(`d${id}`)?.remove() // mermaid's temporary element
  }
}
