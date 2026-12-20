import { useState, type FormEvent } from 'react'
import { api, useUI, useData, type SiteInfo } from './core'
import { formData } from './auth'
export default function Publisher() {
  const q = useData<SiteInfo>('/site')
  const { t } = useUI()
  if (q.error)
    return (
      <button onClick={q.reload}>
        {q.error.message} · {t('重试', 'Retry')}
      </button>
    )
  return q.data ? (
    <Editor key={q.data.revision} value={q.data} reload={q.reload} />
  ) : (
    <div className="loading">{t('加载中', 'Loading')}</div>
  )
}
function Editor({ value, reload }: { value: SiteInfo; reload: () => void }) {
  const { t, toast } = useUI()
  const [busy, lock] = useState(false)
  const [error, fail] = useState('')
  const [articles, setArticles] = useState(value.articles)
  const [downloads, setDownloads] = useState(value.downloads)
  const fields = {
    name: t('网站名称', 'Site name'),
    description: t('首页介绍', 'Introduction'),
    contact: t('联系方式', 'Contact'),
    terms: t('服务条款', 'Terms'),
    privacy: t('隐私政策', 'Privacy policy'),
    refund: t('退款政策', 'Refund policy'),
  }
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (
      busy ||
      !confirm(
        t(
          '公开发布这些内容？请确认不包含密钥或个人信息。',
          'Publish this content? Confirm no secrets or personal data are included.',
        ),
      )
    )
      return
    const f = formData(e.currentTarget)
    lock(true)
    fail('')
    try {
      if (new Set(articles.map((a) => a.id)).size !== articles.length)
        throw Error(t('文章 ID 不得重复', 'Duplicate article ID'))
      await api('/admin/site', {
        method: 'PUT',
        body: { ...f, articles, downloads, revision: value.revision },
      })
      toast(t('已发布', 'Published'))
      reload()
    } catch (e) {
      fail((e as Error).message)
    } finally {
      lock(false)
    }
  }
  return (
    <form className="page" onSubmit={submit}>
      <div className="page-head">
        <h1>{t('网站内容', 'Site editor')}</h1>
        <span className="badge">v{value.revision}</span>
      </div>
      <section className="stack card">
        {(Object.keys(fields) as (keyof typeof fields)[]).map((k) => (
          <label key={k}>
            {fields[k]}
            {k === 'name' || k === 'contact' ? (
              <input
                name={k}
                required={k === 'name'}
                defaultValue={value[k]}
                maxLength={k === 'name' ? 100 : 256}
              />
            ) : (
              <textarea
                name={k}
                rows={4}
                defaultValue={value[k]}
                maxLength={k === 'description' ? 1000 : 16000}
              />
            )}
          </label>
        ))}
      </section>
      <section className="stack card">
        <div className="row spread">
          <h2>{t('帮助文章', 'Help articles')}</h2>
          <button
            type="button"
            onClick={() =>
              setArticles([...articles, { id: crypto.randomUUID(), title: '', category: '', body: '' }])
            }
          >
            + {t('添加文章', 'Add article')}
          </button>
        </div>
        {articles.map((a, i) => (
          <fieldset className="stack" key={i}>
            {(['id', 'title', 'category', 'body'] as const).map((k) => {
              const props = {
                required: true,
                value: a[k],
                onChange: (e: { target: { value: string } }) =>
                  setArticles(articles.map((x, j) => (i === j ? { ...x, [k]: e.target.value } : x))),
              }
              return (
                <label key={k}>
                  {
                    {
                      id: 'ID',
                      title: t('标题', 'Title'),
                      category: t('分类', 'Category'),
                      body: t('正文', 'Body'),
                    }[k]
                  }
                  {k === 'body' ? <textarea rows={6} {...props} /> : <input {...props} />}
                </label>
              )
            })}
            <button
              type="button"
              onClick={() => {
                if (confirm(t('移除这篇文章？', 'Remove article?')))
                  setArticles(articles.filter((_, j) => i !== j))
              }}
            >
              {t('移除', 'Remove')}
            </button>
          </fieldset>
        ))}
      </section>
      <section className="stack card">
        <div className="row spread">
          <h2>{t('客户端下载', 'Downloads')}</h2>
          <button
            type="button"
            onClick={() =>
              setDownloads([...downloads, { name: '', platform: '', version: '', url: '' }])
            }
          >
            + {t('添加下载', 'Add download')}
          </button>
        </div>
        {downloads.map((d, i) => (
          <fieldset key={i} className="grid two">
            {(['name', 'platform', 'version', 'url'] as const).map((k) => (
              <label key={k}>
                {
                  {
                    name: t('名称', 'Name'),
                    platform: t('平台', 'Platform'),
                    version: t('版本', 'Version'),
                    url: 'HTTPS URL',
                  }[k]
                }
                <input
                  type={k === 'url' ? 'url' : 'text'}
                  required
                  value={d[k]}
                  onChange={(e) =>
                    setDownloads(downloads.map((x, j) => (i === j ? { ...x, [k]: e.target.value } : x)))
                  }
                />
              </label>
            ))}
            <button
              type="button"
              onClick={() => {
                if (confirm(t('移除此下载？', 'Remove download?')))
                  setDownloads(downloads.filter((_, j) => i !== j))
              }}
            >
              {t('移除', 'Remove')}
            </button>
          </fieldset>
        ))}
      </section>
      <section className="stack card">
        <label>
          {t('动态码', 'Authenticator code')}
          <input
            name="otp"
            pattern="[0-9]{6}"
            required
            autoComplete="one-time-code"
            inputMode="numeric"
          />
        </label>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <button className="primary" disabled={busy}>
          {t('保存并发布', 'Save and publish')}
        </button>
      </section>
    </form>
  )
}
