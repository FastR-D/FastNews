import { useEffect, useState } from 'react'
import { Alert, Button, Checkbox, Dialog, Select } from '@fastrd/ui-react'
import { X } from 'lucide-react'
import { api, message } from '../api'
import { ErrorMessage } from './Common'

type KnowledgeBase = { id: string; name: string; paper_count?: number }
type ImportResult = { external_id: string; paper_id?: string; created?: boolean; pdf?: string }

const pdfLabels: Record<string, string> = {
  queued: '已加入知识库，等待下载 PDF',
  has_pdf: '论文已有 PDF，已加入知识库',
  no_url: '已加入知识库（缺少可下载链接）',
}

export default function FastReadImportDialog({
  open,
  onClose,
  paperIds,
  titles,
  onImported,
}: {
  open: boolean
  onClose: () => void
  paperIds: string[]
  titles: Record<string, string>
  onImported: () => void
}) {
  const [enabled, setEnabled] = useState<boolean | null>(null)
  const [bases, setBases] = useState<KnowledgeBase[]>([])
  const [knowledgeId, setKnowledgeId] = useState('')
  const [organize, setOrganize] = useState(false)
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [results, setResults] = useState<ImportResult[] | null>(null)
  const [readUrl, setReadUrl] = useState('')
  const [key, setKey] = useState('')
  useEffect(() => {
    if (!open) return
    setResults(null)
    setError('')
    setReadUrl('')
    setKey(crypto.randomUUID())
    setLoading(true)
    api<{ enabled: boolean; items: KnowledgeBase[] }>('api/integrations/fastread/knowledge-bases')
      .then((value) => {
        setEnabled(value.enabled)
        setBases(value.items || [])
        setKnowledgeId(value.items?.[0]?.id || '')
      })
      .catch((e) => {
        setEnabled(null)
        setError(message(e))
      })
      .finally(() => setLoading(false))
  }, [open])
  async function submit() {
    setBusy(true)
    setError('')
    try {
      const value = await api<{ results: ImportResult[]; read_url?: string }>(
        'api/integrations/fastread/import',
        {
          method: 'POST',
          body: JSON.stringify({
            knowledge_base_id: knowledgeId,
            paper_ids: paperIds,
            organize,
            idempotency_key: key,
          }),
        },
      )
      setResults(value.results || [])
      setReadUrl(value.read_url || '')
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy(false)
    }
  }
  const counts = (results || []).reduce<Record<string, number>>((sum, item) => {
    const key = item.pdf || 'unknown'
    sum[key] = (sum[key] || 0) + 1
    return sum
  }, {})
  return (
    <Dialog open={open} dismissible={false} onClose={onClose} label="导入到 FastRead 知识库">
      <div className="fastui-modal-body">
        <div className="flex items-center justify-between gap-3">
          <h2 className="fastui-heading my-2">导入到 FastRead 知识库</h2>
          <Button variant="icon" aria-label="关闭导入对话框" onClick={onClose}>
            <X size={16} />
          </Button>
        </div>
        {loading ? (
          <p className="text-[var(--fastui-muted)]">正在读取 FastRead 知识库…</p>
        ) : enabled === false ? (
          <Alert tone="info">
            批量导入尚未启用。管理员需要登记 fastnews-sync 服务身份并在 FastNews 配置
            FASTNEWS_SYNC_CLIENT_SECRET。
          </Alert>
        ) : results ? (
          <>
            <p>已提交 {results.length} 篇论文。</p>
            <ul className="fastui-list">
              {Object.entries(counts).map(([status, count]) => (
                <li key={status}>
                  {pdfLabels[status] || '已提交'}：{count} 篇
                </li>
              ))}
            </ul>
            <ul className="fastui-list">
              {results.slice(0, 20).map((item) => (
                <li key={item.external_id}>
                  {titles[item.external_id] || item.external_id}
                  <span className="text-[var(--fastui-muted)]">
                    {' '}
                    · {pdfLabels[item.pdf || ''] || '已提交'}
                  </span>
                </li>
              ))}
            </ul>
            {results.length > 20 && <p className="text-[var(--fastui-muted)]">仅显示前 20 篇。</p>}
            {readUrl && (
              <p>
                <a href={`${readUrl}/`} target="_blank" rel="noreferrer">
                  在 FastRead 查看下载进度
                </a>
              </p>
            )}
            <div className="flex flex-wrap justify-end gap-2">
              <Button variant="primary" onClick={onImported}>
                完成
              </Button>
            </div>
          </>
        ) : (
          <>
            <p className="text-[var(--fastui-muted)]">
              将 {paperIds.length} 篇论文加入你在 FastRead 的知识库，并自动从来源页下载 PDF。
            </p>
            <label className="fastui-field">
              知识库
              <Select
                aria-label="目标知识库"
                value={knowledgeId}
                onChange={(e) => setKnowledgeId(e.target.value)}
                disabled={bases.length === 0}
              >
                {bases.map((base) => (
                  <option key={base.id} value={base.id}>
                    {base.name}
                    {base.paper_count !== undefined ? `（${base.paper_count} 篇）` : ''}
                  </option>
                ))}
              </Select>
            </label>
            {bases.length === 0 && (
              <Alert tone="info">FastRead 中还没有知识库，请先在 FastRead 创建。</Alert>
            )}
            <label className="flex items-center gap-2">
              <Checkbox checked={organize} onChange={(e) => setOrganize(e.target.checked)} />
              导入后自动智能整理（每篇一次模型任务，消耗模型额度）
            </label>
            <ErrorMessage error={error} />
            <div className="flex flex-wrap justify-end gap-2">
              <Button onClick={onClose}>取消</Button>
              <Button
                variant="primary"
                loading={busy}
                disabled={!knowledgeId || paperIds.length === 0}
                onClick={submit}
              >
                导入 {paperIds.length} 篇
              </Button>
            </div>
          </>
        )}
        {error && results && <ErrorMessage error={error} />}
      </div>
    </Dialog>
  )
}
