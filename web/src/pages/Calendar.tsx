import { useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Button, Select, TextField, EmptyState } from '@fastrd/ui-react'
import { ArrowUpRight, RefreshCw, MapPin, CalendarDays } from 'lucide-react'
import { api, message, safeURL } from '../api'
import { useApp } from '../context'
import { Busy, ErrorMessage, PageHeading, Pagination } from '../components/Common'

type Event = {
  kind: string
  label: string
  raw: string
  timezone: string
  at?: string
  round?: string
}
type Edition = {
  id: string
  title: string
  description: string
  category: string
  rank: string
  year: number
  url: string
  sourceUrl: string
  date: string
  place: string
  events: Event[]
}
type Data = {
  editions: Edition[]
  total: number
  page: number
  pages: number
  years: number[]
  categories: string[]
  revision: string
  updatedAt?: string
}
const categories: Record<string, string> = {
  AI: '人工智能',
  SE: '软件工程',
  SC: '网络与信息安全',
  DS: '体系结构与分布计算',
  NW: '计算机网络',
  DB: '数据库与数据挖掘',
  CT: '计算理论',
  CG: '图形与多媒体',
  HI: '人机交互',
  MX: '交叉与新兴',
}
const paperConferences: Record<string, string> = {
  'AI/iclr': 'iclr',
  'AI/icml': 'icml',
  'AI/nips': 'neurips',
  'SC/ccs': 'ccs',
  'SC/ndss': 'ndss',
  'SC/sp': 'ieee-sp',
  'SC/uss': 'usenix',
  'SE/ase': 'ase',
  'SE/fse': 'fse',
  'SE/icse': 'icse',
  'SE/issta': 'issta',
}
function remaining(at: string, now: number) {
  const minutes = Math.ceil((Date.parse(at) - now) / 60000)
  if (minutes <= 0) return '已截止'
  if (minutes < 60) return `${minutes} 分钟后`
  if (minutes < 1440) return `${Math.ceil(minutes / 60)} 小时后`
  return `${Math.ceil(minutes / 1440)} 天后`
}
export default function Calendar() {
  const { profile, notify } = useApp()
  const [params, setParams] = useSearchParams()
  const [data, setData] = useState<Data | null>(null),
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false),
    [syncing, setSyncing] = useState(false)
  const [query, setQuery] = useState(params.get('q') || '')
  const [now, setNow] = useState(Date.now())
  const [timezone, setTimezone] = useState('Asia/Shanghai')
  const key = params.toString()
  const [refresh, setRefresh] = useState(0)
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 60000)
    return () => clearInterval(t)
  }, [])
  useEffect(() => {
    setQuery(params.get('q') || '')
  }, [key])
  useEffect(() => {
    const controller = new AbortController()
    setBusy(true)
    setError('')
    api<Data>(`api/calendar?${key}`, { signal: controller.signal })
      .then(setData)
      .catch((e) => {
        if (!controller.signal.aborted) setError(message(e))
      })
      .finally(() => {
        if (!controller.signal.aborted) setBusy(false)
      })
    return () => controller.abort()
  }, [key, refresh])
  function filter(name: string, value: string) {
    setParams((previous) => {
      const next = new URLSearchParams(previous)
      value ? next.set(name, value) : next.delete(name)
      if (name !== 'page') next.delete('page')
      return next
    })
  }
  async function sync() {
    setSyncing(true)
    try {
      await api('api/admin/collection/calendar', { method: 'POST', body: '{}' })
      notify('CCF DDL 同步已加入队列，可在进程管理查看')
    } catch (e) {
      setError(message(e))
    } finally {
      setSyncing(false)
    }
  }
  return (
    <>
      <PageHeading
        title="会议日程"
        action={
          <div className="calendar-heading-actions">
            <Button onClick={() => setRefresh((v) => v + 1)} aria-label="刷新会议日程">
              <RefreshCw size={15} />
            </Button>
            {profile?.role === 'admin' && (
              <>
                <Button loading={syncing} onClick={sync}>
                  同步日程
                </Button>
                <Link className="reading-action" to="/admin/jobs/">
                  进程管理
                </Link>
              </>
            )}
          </div>
        }
      />
      <form
        className="calendar-filters"
        onSubmit={(e) => {
          e.preventDefault()
          filter('q', query.trim())
        }}
      >
        <div className="calendar-search">
          <TextField
            aria-label="搜索会议日程"
            placeholder="会议名称、研究方向或地点"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          <Button type="submit" variant="primary">
            搜索
          </Button>
        </div>
        <Select
          aria-label="日程领域"
          value={params.get('category') || ''}
          onChange={(e) => filter('category', e.target.value)}
        >
          <option value="">全部领域</option>
          {data?.categories.map((c) => (
            <option key={c} value={c}>
              {categories[c] || c}
            </option>
          ))}
        </Select>
        <Select
          aria-label="日程级别"
          value={params.get('rank') || ''}
          onChange={(e) => filter('rank', e.target.value)}
        >
          <option value="">全部级别</option>
          {['A', 'B', 'C', 'N'].map((r) => (
            <option key={r} value={r}>
              {r === 'N' ? '未评级' : `CCF ${r}`}
            </option>
          ))}
        </Select>
        <Select
          aria-label="日程年份"
          value={params.get('year') || ''}
          onChange={(e) => filter('year', e.target.value)}
        >
          <option value="">全部年份</option>
          {data?.years.map((y) => (
            <option key={y}>{y}</option>
          ))}
        </Select>
        <Select
          aria-label="日程范围"
          value={params.get('view') || ''}
          onChange={(e) => filter('view', e.target.value)}
        >
          <option value="">近期与待定</option>
          <option value="upcoming">尚有截止时间</option>
          <option value="all">全部历史</option>
        </Select>
        <Select
          aria-label="日程显示时区"
          value={timezone}
          onChange={(e) => setTimezone(e.target.value)}
        >
          <option value="Asia/Shanghai">北京时间</option>
          <option value="UTC">UTC</option>
          <option value="source">来源原时区</option>
        </Select>
      </form>
      <div className="calendar-meta">
        <span>{data?.total || 0} 届会议</span>
        <span>
          每天更新
          {data?.updatedAt
            ? ` · ${new Date(data.updatedAt).toLocaleString('zh-CN')}`
            : ' · 等待首次同步'}
        </span>
        <a href="https://github.com/ccfddl/ccf-deadlines" target="_blank" rel="noreferrer">
          CCF DDL · MIT
        </a>
      </div>
      <ErrorMessage error={error} />
      {busy ? (
        <Busy />
      ) : !data?.editions.length ? (
        <EmptyState title="没有匹配的会议日程" />
      ) : (
        <div className="calendar-grid">
          {data.editions.map((e) => {
            const paperConference = paperConferences[e.id.split('/').slice(0, 2).join('/')]
            const next = e.events
              .filter((v) => v.at && Date.parse(v.at) > now)
              .sort((a, b) => Date.parse(a.at!) - Date.parse(b.at!))[0]
            return (
              <article className="calendar-card" key={e.id}>
                <header>
                  <div>
                    <div className="calendar-badges">
                      <span>{categories[e.category] || e.category}</span>
                      {e.rank && e.rank !== 'N' && <span>CCF {e.rank}</span>}
                    </div>
                    <h2>
                      {e.title} <span>{e.year}</span>
                    </h2>
                  </div>
                  {next?.at && (
                    <span className="calendar-countdown">{remaining(next.at, now)}</span>
                  )}
                </header>
                <p className="calendar-description">{e.description}</p>
                <div className="calendar-location">
                  {e.date && (
                    <span>
                      <CalendarDays size={14} />
                      {e.date}
                    </span>
                  )}
                  {e.place && (
                    <span>
                      <MapPin size={14} />
                      {e.place}
                    </span>
                  )}
                </div>
                <ol className="calendar-events">
                  {e.events.map((v, i) => (
                    <li key={`${v.kind}-${i}`} className={v === next ? 'next' : ''}>
                      <div>
                        <strong>{v.label}</strong>
                        {v.round && <span>{v.round}</span>}
                      </div>
                      <div>
                        <time dateTime={v.at}>
                          {v.at && timezone !== 'source'
                            ? new Intl.DateTimeFormat('zh-CN', {
                                timeZone: timezone,
                                year: 'numeric',
                                month: '2-digit',
                                day: '2-digit',
                                hour: '2-digit',
                                minute: '2-digit',
                                hourCycle: 'h23',
                              }).format(new Date(v.at))
                            : v.raw === 'TBD'
                              ? '待公布'
                              : v.raw}
                        </time>
                        <span>
                          {timezone === 'source' || !v.at
                            ? v.timezone
                            : timezone === 'UTC'
                              ? 'UTC'
                              : 'UTC+8'}
                          {v.at ? ` · ${remaining(v.at, now)}` : ''}
                        </span>
                      </div>
                    </li>
                  ))}
                </ol>
                <footer>
                  {safeURL(e.url) && (
                    <a className="reading-action" href={e.url} target="_blank" rel="noreferrer">
                      会议官网 <ArrowUpRight size={14} />
                    </a>
                  )}
                  <a
                    className="reading-action"
                    href={safeURL(e.sourceUrl)}
                    target="_blank"
                    rel="noreferrer"
                  >
                    日程出处
                  </a>
                  {paperConference && (
                    <Link
                      className="reading-action"
                      to={`/top-conf/?conference=${paperConference}&year=${e.year}`}
                    >
                      浏览论文
                    </Link>
                  )}
                </footer>
              </article>
            )
          })}
        </div>
      )}
      <Pagination
        page={data?.page || 1}
        total={data?.total || 0}
        size={12}
        onChange={(page) => filter('page', String(page))}
      />
    </>
  )
}
