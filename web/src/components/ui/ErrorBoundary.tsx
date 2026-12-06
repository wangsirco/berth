// Adapted from github.com/wangsirco/wharf (web/src/components/error-boundary.tsx), Copyright (c) Wharf authors, MIT License.
import { Component, type ReactNode } from 'react'
import { translate, pickLocale } from '@/lib/i18n'

// After the panel is updated, a page still open asks for script files that are gone; a
// fresh load fixes that, so it happens on its own (once a minute at most).
const staleBuild = (e: Error) => /dynamically imported module|Importing a module script failed|error loading dynamically imported/i.test(e.message)

// ErrorBoundary: when something on the page breaks, say so where it broke instead of
// losing the whole page. inline: a small box in place of the broken part, with "try again".
export class ErrorBoundary extends Component<{ children: ReactNode; inline?: boolean }, { error: Error | null }> {
  state = { error: null as Error | null }
  static getDerivedStateFromError(error: Error) { return { error } }
  componentDidCatch(error: Error) {
    console.error(error)
    if (staleBuild(error)) {
      const last = Number(sessionStorage.getItem('berth.reloaded') ?? 0)
      if (Date.now() - last > 60000) { sessionStorage.setItem('berth.reloaded', String(Date.now())); location.reload() }
    }
  }
  render() {
    if (!this.state.error) return this.props.children
    const l = pickLocale(localStorage.getItem('berth.locale') ?? '', navigator.language)
    if (this.props.inline) return (
      <div role="alert" className="m-4 rounded-[var(--radius-box)] border border-bad/40 bg-bad/5 p-4 text-[13px]">
        <b className="font-semibold">{translate(l, 'common.error_part')}</b>
        <pre className="num mt-2 overflow-auto whitespace-pre-wrap text-xs text-mute">{this.state.error.message}</pre>
        <div className="mt-3 flex gap-2">
          <button className="rounded-[var(--radius-box)] border border-line px-3 py-1 text-sm" onClick={() => this.setState({ error: null })}>{translate(l, 'common.try_again')}</button>
          <button className="rounded-[var(--radius-box)] border border-line px-3 py-1 text-sm" onClick={() => location.reload()}>{translate(l, 'common.reload_page')}</button>
        </div>
      </div>
    )
    return (
      <div className="mx-auto mt-24 max-w-lg rounded-[var(--radius-box)] border border-line p-6">
        <h1 className="text-base font-semibold">{translate(l, 'common.error_title')}</h1>
        <pre className="num mt-3 overflow-auto whitespace-pre-wrap text-xs text-mute">{this.state.error.message}</pre>
        <button className="mt-4 rounded-[var(--radius-box)] border border-line px-3 py-1 text-sm" onClick={() => location.reload()}>
          {translate(l, 'common.reload_page')}
        </button>
      </div>
    )
  }
}
