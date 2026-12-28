import { localIds } from './baseIds'
import Markdown from './Markdown'

// Lessons is the text of a lessons page (F-0752), each card it cites a link.
export default function Lessons({ children, under }: { children: string; under?: number }) {
  return <Markdown under={under}>{children.replace(localIds(/(?<!\[\[)\b[FETB]-\d{4,}\b/g), '[[$&]]')}</Markdown>
}
