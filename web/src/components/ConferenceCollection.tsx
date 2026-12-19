import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Button, Dialog, Select, TextField } from '@fastrd/ui-react'
import { api, message } from '../api'
import { useApp } from '../context'
import { ErrorMessage } from './Common'

type Source = { provider: string; label: string; years?: number[]; notes: string }
type Conference = { id: string; name: string; domain: string; sources: Source[] }
export default function ConferenceCollection({
  initialConference = '',
  initialYear = '',
}: {
  initialConference?: string
  initialYear?: string
}) {
  const { profile, notify } = useApp()
  const [open, setOpen] = useState(false)
  const [conferences, setConferences] = useState<Conference[]>([])
  const [conference, setConference] = useState('ase')
  const [year, setYear] = useState('2025')
  const [provider, setProvider] = useState('researchr')
  const [mode, setMode] = useState('collect')
  const [limit, setLimit] = useState('30')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const current = conferences.find((c) => c.id === conference)
  const source = current?.sources.find((s) => s.provider === provider)
  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    setError('')
    api<{ conferences: Conference[] }>('api/conference-sources', { signal: controller.signal })
      .then((result) => {
        setConferences(result.conferences)
        const selected =
          result.conferences.find((c) => c.id === initialConference) ||
          result.conferences.find((c) => c.id === 'ase') ||
          result.conferences[0]
        if (!selected) return
        setConference(selected.id)
        const next =
          selected.sources.find((s) => s.years?.includes(Number(initialYear))) ??
          (initialYear ? selected.sources.find((s) => !s.years) : undefined) ??
          selected.sources[0]
        setProvider(next.provider)
        setMode(next.provider === 'iclr-snapshot' ? 'index' : 'collect')
        setYear(
          initialYear && (!next.years || next.years.includes(Number(initialYear)))
            ? initialYear
            : String(next.years?.[0] || new Date().getFullYear()),
        )
      })
      .catch((e) => {
        if (!controller.signal.aborted) setError(message(e))
      })
    return () => controller.abort()
  }, [open, initialConference, initialYear])
  if (profile?.role !== 'admin') return null
  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await api('api/admin/collection/conference', {
        method: 'POST',
        body: JSON.stringify({
          conference,
          year: Number(year),
          provider,
          mode,
          abstractLimit: Number(limit),
        }),
      })
      setOpen(false)
      notify('会议任务已加入队列，可在进程管理查看进度')
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      <Button variant="primary" onClick={() => setOpen(true)}>
        采集与整理
      </Button>
      <Dialog
        open={open}
        onClose={() => !busy && setOpen(false)}
        aria-labelledby="conference-task-title"
        className="conference-task-dialog"
      >
        <header>
          <h2 id="conference-task-title">会议采集与整理</h2>
          <Button
            variant="icon"
            aria-label="关闭会议采集"
            onClick={() => setOpen(false)}
            disabled={busy}
          >
            ×
          </Button>
        </header>
        <form onSubmit={submit} className="conference-task-form">
          <ErrorMessage error={error} />
          <fieldset disabled={busy}>
            <label className="fastui-field">
              会议
              <Select
                aria-label="采集会议"
                value={conference}
                onChange={(e) => {
                  const selected = conferences.find((c) => c.id === e.target.value)!
                  setConference(selected.id)
                  setProvider(selected.sources[0].provider)
                  setMode(selected.sources[0].provider === 'iclr-snapshot' ? 'index' : 'collect')
                  setYear(String(selected.sources[0].years?.[0] || new Date().getFullYear()))
                }}
              >
                {conferences.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </Select>
            </label>
            <label className="fastui-field">
              年份
              {source?.years ? (
                <Select
                  aria-label="采集年份"
                  value={year}
                  onChange={(e) => setYear(e.target.value)}
                >
                  {source.years.map((y) => (
                    <option key={y}>{y}</option>
                  ))}
                </Select>
              ) : (
                <TextField
                  aria-label="采集年份"
                  type="number"
                  required
                  min={2000}
                  max={new Date().getFullYear() + 1}
                  value={year}
                  onChange={(e) => setYear(e.target.value)}
                />
              )}
            </label>
            <label className="fastui-field conference-wide">
              采集来源
              <Select
                aria-label="论文采集来源"
                value={provider}
                onChange={(e) => {
                  const next = current!.sources.find((s) => s.provider === e.target.value)!
                  setProvider(next.provider)
                  setMode(next.provider === 'iclr-snapshot' ? 'index' : 'collect')
                  if (next.years && !next.years.includes(Number(year)))
                    setYear(String(next.years[0]))
                }}
              >
                {current?.sources.map((s) => (
                  <option key={s.provider} value={s.provider}>
                    {s.label}
                  </option>
                ))}
              </Select>
            </label>
            {source && <p className="conference-source-note conference-wide">{source.notes}</p>}
            <label className="fastui-field conference-wide">
              处理步骤
              <Select
                aria-label="会议处理步骤"
                value={mode}
                onChange={(e) => setMode(e.target.value)}
              >
                <option value="collect">采集论文与原始摘要</option>
                <option value="index">采集 → 生成分类报告（不调用模型）</option>
                <option value="full">采集 → AI 分类总结 → 生成报告</option>
                <option value="summarize">整理已有论文 → 生成报告</option>
              </Select>
            </label>
            {(provider === 'iclr-proceedings' || provider === 'neurips-proceedings') &&
              mode !== 'summarize' && (
                <label className="fastui-field conference-wide">
                  本次补全原始摘要
                  <Select
                    aria-label="原始摘要补全上限"
                    value={limit}
                    onChange={(e) => setLimit(e.target.value)}
                  >
                    <option value="30">最多 30 篇缺失摘要</option>
                    <option value="100">最多 100 篇缺失摘要</option>
                    <option value="0">全部缺失摘要</option>
                  </Select>
                </label>
              )}
            {mode === 'index' && (
              <p className="conference-source-note conference-wide">
                使用已有总结或原始摘要，缺少分类的论文归入未分类。报告将更新到顶会报告库。
              </p>
            )}
            {(mode === 'full' || mode === 'summarize') && (
              <p className="conference-source-note conference-wide">
                使用管理员配置的论文总结模型，逐篇保存。中断后选择「整理已有论文」可从断点继续。
              </p>
            )}
            <p className="conference-source-note conference-wide">
              会议任务不限制总时长。关闭页面后仍会运行，可在进程管理中手动停止。
            </p>
          </fieldset>
          <footer>
            <Link className="reading-action" to="/admin/jobs/">
              进程管理
            </Link>
            <Button type="submit" variant="primary" loading={busy} disabled={!source}>
              加入任务队列
            </Button>
          </footer>
        </form>
      </Dialog>
    </>
  )
}
