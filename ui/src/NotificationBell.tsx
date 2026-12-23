import { useEffect, useRef, useState } from 'react'
import { classifyEvent, dreamWaiting, eventHref, useNotifications } from './notifications'
import { useT } from './i18n'

// Sino de notificações no Nav (F-0160): badge de não-lidos, dropdown com as
// últimas mudanças do projeto ativo e o toggle que silencia o sino (só o
// sino — o live-refresh das telas não passa por aqui).

function ageMinutes(at: string): number {
  const ms = Date.now() - Date.parse(at)
  return isNaN(ms) ? 0 : Math.max(0, Math.floor(ms / 60_000))
}

export default function NotificationBell() {
  const notif = useNotifications()
  const { t } = useT()
  const [open, setOpen] = useState(false)
  const wrapRef = useRef<HTMLSpanElement>(null)

  // Fecha ao clicar fora ou com Escape.
  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [open])

  if (!notif) return null
  const {
    items,
    unread,
    unreadAction,
    enabled,
    setEnabled,
    markAllSeen,
    native,
    nativePermission,
    enableNative,
    disableNative,
  } = notif

  // Abrir o dropdown é ler: zera o badge no ato (C3 da spec).
  const toggleOpen = () => {
    const next = !open
    setOpen(next)
    if (next) markAllSeen()
  }

  return (
    <span className="notif-wrap" ref={wrapRef}>
      <button
        type="button"
        className="notif-bell"
        aria-label={t.notif.aria}
        title={t.notif.aria}
        onClick={toggleOpen}
      >
        🔔
        {enabled && unread > 0 && (
          <span
            className={
              unreadAction > 0 ? 'notif-badge notif-badge-action' : 'notif-badge'
            }
          >
            {unread > 9 ? '9+' : unread}
          </span>
        )}
      </button>
      {open && (
        <div className="notif-dropdown">
          <div className="notif-head">{t.notif.title}</div>
          {items.length === 0 ? (
            <p className="notif-empty">{t.notif.empty}</p>
          ) : (
            <ul className="notif-list">
              {items.map((ev) => {
                const href = eventHref(ev)
                const waiting = dreamWaiting(ev)
                const subject = waiting > 0 ? 'Dreaming' : ev.entity_id
                const label = waiting > 0 ? t.notif.dreamDecide(waiting) :
                  (t.history.typeLabels as Record<string, string>)[ev.type] ??
                  ev.type
                return (
                  <li key={ev.id} className="notif-item">
                    {href ? (
                      <a className="card-id" href={href} onClick={() => setOpen(false)}>
                        {subject}
                      </a>
                    ) : (
                      <span className="card-id">{subject}</span>
                    )}
                    <span className="notif-type">{label}</span>
                    {classifyEvent(ev) === 'action' && (
                      <span className="notif-chip-action">{t.notif.actionChip}</span>
                    )}
                    {ev.payload?.by && <span className="badge">→ {ev.payload.by}</span>}
                    {ev.payload?.excerpt && (
                      <span className="notif-excerpt">{ev.payload.excerpt}</span>
                    )}
                    <span className="notif-meta">
                      {ev.actor} · {t.notif.age(ageMinutes(ev.at))}
                    </span>
                  </li>
                )
              })}
            </ul>
          )}
          <div className="notif-foot">
            <button
              type="button"
              role="switch"
              aria-checked={enabled}
              className="notif-toggle"
              onClick={() => setEnabled(!enabled)}
            >
              {enabled ? t.notif.toggleOn : t.notif.toggleOff}
            </button>
            {enabled && (
              <button
                type="button"
                role="switch"
                aria-checked={native}
                className="notif-toggle"
                disabled={
                  nativePermission === 'denied' || nativePermission === 'unsupported'
                }
                title={
                  nativePermission === 'denied'
                    ? t.notif.nativeDenied
                    : nativePermission === 'unsupported'
                      ? t.notif.nativeUnsupported
                      : undefined
                }
                onClick={() => (native ? disableNative() : void enableNative())}
              >
                {native ? t.notif.nativeToggleOn : t.notif.nativeToggleOff}
              </button>
            )}
          </div>
        </div>
      )}
    </span>
  )
}
