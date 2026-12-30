import { Fragment } from 'react'
import type { IdeaNotice as Notice } from './api'
import { useT } from './i18n'

// IdeaNotice (F-0809) avisa que há ideias sobre o assunto da consulta. Fica fora
// da lista porque ideia é matéria-prima, não conhecimento conferido (F-0312).
export default function IdeaNotice({ notice }: { notice?: Notice }) {
  const { t } = useT()
  if (!notice) return null
  const more = notice.total - notice.ids.length
  return (
    <p className="muted idea-notice">
      {t.search.ideas}{' '}
      {notice.ids.map((id, i) => (
        <Fragment key={id}>
          {i > 0 && ', '}
          <a className="usage-id" href={`#/ideas?search=${id}`}>
            {id}
          </a>
        </Fragment>
      ))}
      {more > 0 && (
        <>
          {' '}
          <a href="#/ideas">{t.search.moreIdeas(more)}</a>
        </>
      )}
    </p>
  )
}
