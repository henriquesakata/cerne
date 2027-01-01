import { beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import '@testing-library/jest-dom/vitest'
import type { LifecycleEvent, ModelsChange } from './api'

// O provider/sino só importam fetchEvents de ./api e useProjects de ./live;
// os mocks abaixo isolam o componente do EventSource e do fetch reais.
const fetchEventsMock = vi.fn<() => Promise<LifecycleEvent[]>>()
const fetchEventsForMock = vi.fn<(pid: string) => Promise<LifecycleEvent[]>>()
vi.mock('./api', () => ({
  fetchEvents: () => fetchEventsMock(),
  fetchEventsFor: (pid: string) => fetchEventsForMock(pid),
}))
// live.modelsChange (F-0311): o último refresh do catálogo anunciado no SSE.
const live: { modelsChange: ModelsChange | null; version: number; lastChange: { pid: string } | null } = {
  modelsChange: null,
  version: 0,
  lastChange: null,
}
vi.mock('./live', () => ({
  useProjects: () => ({
    projects: [],
    activePid: 'p1',
    setActivePid: () => {},
    changed: new Set<string>(),
    version: live.version,
    lastChange: live.lastChange,
    modelsChange: live.modelsChange,
  }),
}))

import { NotificationsProvider } from './notifications'
import NotificationBell from './NotificationBell'

function ev(id: string, ageMs: number, entity = 'F-0001'): LifecycleEvent {
  return {
    id,
    at: new Date(Date.now() - ageMs).toISOString(),
    entity_id: entity,
    type: 'feature.approved',
    actor: 'human:henrique',
  }
}

function mount() {
  return render(
    <NotificationsProvider>
      <NotificationBell />
    </NotificationsProvider>,
  )
}

beforeEach(() => {
  cleanup()
  localStorage.clear()
  fetchEventsMock.mockReset()
  fetchEventsForMock.mockReset()
  live.modelsChange = null
  live.version = 0
  live.lastChange = null
})

describe('NotificationBell', () => {
  // C1: evento novo com notificações ativadas → badge com a contagem.
  it('mostra badge com a contagem de não-lidos', async () => {
    fetchEventsMock.mockResolvedValue([ev('1', 60_000), ev('2', 120_000)])
    mount()
    await waitFor(() => expect(screen.getByText('2')).toBeInTheDocument())
  })

  // C3: abrir o dropdown zera o badge e persiste o último-visto por projeto.
  it('abrir dropdown zera badge e sobrevive a remount', async () => {
    fetchEventsMock.mockResolvedValue([ev('1', 60_000)])
    const first = mount()
    await waitFor(() => expect(screen.getByText('1')).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    expect(screen.queryByText('1')).not.toBeInTheDocument()
    expect(localStorage.getItem('cerne.notif.lastSeen.p1')).toBeTruthy()
    first.unmount()
    mount()
    await waitFor(() => expect(fetchEventsMock).toHaveBeenCalledTimes(2))
    expect(screen.queryByText('1')).not.toBeInTheDocument()
  })

  // C4 (parte visual): sem eventos na janela → estado vazio, sem badge.
  it('sem eventos recentes mostra estado vazio', async () => {
    fetchEventsMock.mockResolvedValue([ev('1', 20 * 60_000)])
    mount()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    await waitFor(() =>
      expect(screen.getByText('Sem notificações recentes')).toBeInTheDocument(),
    )
  })

  // C5: toggle off persiste e suprime o badge com não-lidos novos.
  it('toggle desliga badge e persiste em localStorage', async () => {
    fetchEventsMock.mockResolvedValue([ev('1', 60_000)])
    const first = mount()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    await waitFor(() =>
      expect(screen.getByRole('switch', { name: /^Notificações:/ })).toBeInTheDocument(),
    )
    fireEvent.click(screen.getByRole('switch', { name: /^Notificações:/ }))
    expect(localStorage.getItem('cerne.notif.enabled')).toBe('false')
    first.unmount()
    // Não-lidos novos (marcador limpo) + toggle off → nenhum badge.
    localStorage.removeItem('cerne.notif.lastSeen.p1')
    mount()
    await waitFor(() => expect(fetchEventsMock).toHaveBeenCalledTimes(2))
    expect(screen.queryByText('1')).not.toBeInTheDocument()
  })

  // C6: item de feature aponta para a página da entidade.
  it('notificação de feature vira link para #/f/<id>', async () => {
    fetchEventsMock.mockResolvedValue([ev('1', 60_000, 'F-0042')])
    mount()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    const link = await screen.findByRole('link', { name: /F-0042/ })
    expect(link).toHaveAttribute('href', '#/f/F-0042')
  })

  // F-0161 C10: não-lido de ação → badge de alerta + chip "ação" no item.
  it('evento de ação destaca badge e item com chip', async () => {
    fetchEventsMock.mockResolvedValue([
      { ...ev('1', 60_000, 'F-0100'), type: 'feature.created' },
    ])
    mount()
    await waitFor(() => expect(screen.getByText('1')).toBeInTheDocument())
    expect(document.querySelector('.notif-badge-action')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    expect(screen.getByText('ação')).toBeInTheDocument()
  })

  it('não-lido só de ciência mantém badge padrão, sem chip', async () => {
    fetchEventsMock.mockResolvedValue([ev('1', 60_000)])
    mount()
    await waitFor(() => expect(screen.getByText('1')).toBeInTheDocument())
    expect(document.querySelector('.notif-badge-action')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    expect(screen.queryByText('ação')).not.toBeInTheDocument()
  })

  // F-0161 C6: permissão negada → switch nativo desabilitado com dica.
  it('permissão negada desabilita o switch nativo com dica', async () => {
    vi.stubGlobal(
      'Notification',
      class {
        static permission = 'denied'
        static requestPermission = vi.fn()
      },
    )
    fetchEventsMock.mockResolvedValue([])
    mount()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    const sw = await screen.findByRole('switch', { name: /sistema/i })
    expect(sw).toBeDisabled()
    expect(sw).toHaveAttribute('title', expect.stringContaining('negada'))
    vi.unstubAllGlobals()
  })

  // F-0161: sem API Notification → switch nativo desabilitado (unsupported).
  it('sem suporte do navegador o switch nativo fica desabilitado', async () => {
    fetchEventsMock.mockResolvedValue([])
    mount()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    const sw = await screen.findByRole('switch', { name: /sistema/i })
    expect(sw).toBeDisabled()
  })

  // F-0163 C6: errata.added com excerpt no payload → excerpt visível no item.
  it('errata.added mostra o excerpt no item do dropdown', async () => {
    fetchEventsMock.mockResolvedValue([
      {
        ...ev('1', 60_000, 'F-0420'),
        type: 'errata.added',
        payload: { excerpt: 'Referência movida para o sucessor.' },
      },
    ])
    mount()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    await waitFor(() =>
      expect(screen.getByText('Referência movida para o sucessor.')).toBeInTheDocument(),
    )
  })

  // F-0161 C1 (via UI): ativar o switch nativo pede permissão e persiste.
  it('ativar o switch nativo persiste após permissão concedida', async () => {
    const req = vi.fn().mockResolvedValue('granted')
    vi.stubGlobal(
      'Notification',
      class {
        static permission = 'default'
        static requestPermission = req
      },
    )
    fetchEventsMock.mockResolvedValue([])
    mount()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    fireEvent.click(await screen.findByRole('switch', { name: /sistema/i }))
    await waitFor(() =>
      expect(localStorage.getItem('cerne.notif.native')).toBe('true'),
    )
    expect(req).toHaveBeenCalled()
    vi.unstubAllGlobals()
  })

  // F-0310 critério 8: a régua nova chega ao sininho pelo formatador
  // compartilhado, sem mudar o call site. O sino só mostra a janela de
  // NOTIF_WINDOW_MS (15 min), então a prova é a unidade por extenso:
  // "há 5 minutos" (a régua antiga dava "há 5 min").
  it('F-0310 critério 8: o sininho usa a régua nova', async () => {
    fetchEventsMock.mockResolvedValue([ev('e1', 5 * 60_000)])
    mount()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    await waitFor(() => expect(screen.getByText(/há 5 minutos/)).toBeInTheDocument())
  })
})

// F-0311 critério 22: o refresh do catálogo que mudou algo aparece no sino,
// nomeando os ids — aplicado antes, avisado depois (D-0005).
describe('NotificationBell — catálogo de modelos (F-0311)', () => {
  it('mostra a atualização do catálogo com os ids adicionados e delistados', async () => {
    fetchEventsMock.mockResolvedValue([])
    live.modelsChange = { at: new Date(Date.now() - 30_000).toISOString(), added: ['m-novo-1'], delisted: ['m-velho-1'] }
    mount()
    await waitFor(() => expect(screen.getByText('1')).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: /notifica/i }))
    expect(screen.getByText(/catálogo de modelos atualizado/i)).toBeInTheDocument()
    expect(screen.getByText('+ m-novo-1 · − m-velho-1')).toBeInTheDocument()
  })

  // F-0723 crit. 7
  it('shows a finished dream pass as an action that leads to the Dreaming screen', async () => {
    fetchEventsMock.mockResolvedValue([
      { ...ev('1', 60_000, 'dream'), type: 'dream.ingested', payload: { accepted: '10' } },
      { ...ev('2', 60_000, 'dream'), type: 'dream.ingested', payload: { accepted: '0' } },
    ])
    mount()
    fireEvent.click(screen.getByRole('button', { name: /notificações/i }))
    expect(await screen.findByRole('link', { name: 'Dreaming' })).toHaveAttribute('href', '#/notes/dreaming')
    expect(screen.getByText('10 propostas para decidir')).toBeInTheDocument()
    expect(screen.getAllByText('ação')).toHaveLength(1)
    expect(screen.getByText('passada concluída')).toBeInTheDocument()
  })
})

// F-0821 crit. 13: the announcement of a check or a read reaches neither the
// bell nor the system; the answer does both.
describe('announced checks', () => {
  const banners: string[] = []
  beforeEach(() => {
    banners.length = 0
    localStorage.setItem('cerne.notif.native', 'true')
    vi.spyOn(document, 'hasFocus').mockReturnValue(false)
    vi.stubGlobal(
      'Notification',
      class {
        static permission = 'granted'
        constructor(_title: string, opts: { body: string }) {
          banners.push(opts.body)
        }
      },
    )
    return () => {
      vi.unstubAllGlobals()
      vi.restoreAllMocks()
    }
  })
  const typed = (type: string): LifecycleEvent => ({ ...ev(type, 60_000), type })
  const starts = [typed('feature.bug_check_started'), typed('feature.spec_review_started')]
  const answers = [typed('feature.bug_checked')]
  const ui = () => (
    <NotificationsProvider>
      <NotificationBell />
    </NotificationsProvider>
  )

  it('on the active project', async () => {
    fetchEventsMock.mockResolvedValue([])
    const view = render(ui())
    await waitFor(() => expect(fetchEventsMock).toHaveBeenCalledTimes(1))
    const arrive = async (evs: LifecycleEvent[]) => {
      fetchEventsMock.mockResolvedValue(evs)
      live.version++
      await act(async () => view.rerender(ui()))
    }

    await arrive(starts)
    expect(document.querySelector('.notif-badge')).not.toBeInTheDocument()
    expect(banners).toEqual([])

    await arrive([...starts, ...answers])
    expect(screen.getByText('1')).toBeInTheDocument()
    expect(banners).toHaveLength(1)
  })

  it('on another project', async () => {
    fetchEventsMock.mockResolvedValue([])
    const view = render(ui())
    const arrive = async (evs: LifecycleEvent[]) => {
      fetchEventsForMock.mockResolvedValue(evs)
      live.lastChange = { pid: 'p2' }
      await act(async () => view.rerender(ui()))
    }

    await arrive(starts)
    expect(banners).toEqual([])

    await arrive([...starts, ...answers])
    expect(banners).toHaveLength(1)
  })
})
