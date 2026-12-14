import React, { useEffect, useState } from 'react';
import { Megaphone, Pin, Plus, Trash2 } from 'lucide-react';
import { apiFetch } from '../api';
import { confirmDialog, toast } from '../components/Feedback';
import { Modal } from '../components/Modal';
import { Topbar } from '../components/Topbar';
import { Announcement } from '../types';
import { ThemeMode } from '../App';

interface Props {
  isAdmin: boolean;
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
}

export const AnnouncementsPage: React.FC<Props> = ({ isAdmin, topbar }) => {
  const [items, setItems] = useState<Announcement[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  const [open, setOpen] = useState(false);
  const [title, setTitle] = useState('');
  const [content, setContent] = useState('');
  const [pinned, setPinned] = useState(false);

  const load = async () => {
    setLoading(true);
    try {
      const data = await apiFetch<Announcement[]>('/api/v1/announcements');
      setItems(data || []);
    } catch (err: any) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      await apiFetch('/api/v1/announcements', {
        method: 'POST',
        body: JSON.stringify({ title, content, pinned }),
      });
      setOpen(false);
      setTitle('');
      setContent('');
      setPinned(false);
      toast('公告已发布', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleDelete = async (id: number) => {
    const ok = await confirmDialog({
      title: '删除公告',
      message: '确认删除该系统公告？',
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/announcements/${id}`, { method: 'DELETE' });
      toast('公告已删除', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  return (
    <>
      <Topbar
        title="公告"
        subtitle="系统通知、节点维护预告与计费变更说明"
        actions={
          isAdmin ? (
            <button onClick={() => setOpen(true)} className="af-btn af-btn-lime">
              <Plus className="h-3.5 w-3.5" /> 发布公告
            </button>
          ) : null
        }
        {...topbar}
      />

      <main className="flex-1 px-5 md:px-10 py-6 space-y-4 max-w-[1760px] w-full mx-auto">
        {error && <div className="af-alert err">{error}</div>}

        {items.length > 0 ? (
          <div className="space-y-3">
            {items.map((item) => (
              <div key={item.id} className="af-card p-5">
                <div className="flex items-start justify-between gap-3">
                  <div className="flex items-center gap-2.5">
                    {item.pinned && (
                      <span className="af-badge warn">
                        <Pin className="h-3 w-3" /> 置顶
                      </span>
                    )}
                    <h3 className="text-[14.5px] font-semibold">{item.title}</h3>
                  </div>
                  <div className="flex items-center gap-2 shrink-0">
                    <span className="mono text-[11.5px]" style={{ color: 'var(--text-faint)' }}>
                      {new Date(item.created_at).toLocaleString()}
                    </span>
                    {isAdmin && (
                      <button
                        onClick={() => handleDelete(item.id)}
                        className="af-icon-btn af-icon-btn-err"
                        title="删除"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    )}
                  </div>
                </div>
                <div
                  className="mt-3 pt-3 border-t text-[13px] whitespace-pre-wrap leading-relaxed"
                  style={{ borderColor: 'var(--border-soft)', color: 'var(--text-dim)' }}
                >
                  {item.content}
                </div>
              </div>
            ))}
          </div>
        ) : (
          !loading && (
            <div className="af-card py-16 px-6 flex flex-col items-center justify-center text-center">
              <div
                className="w-12 h-12 flex items-center justify-center border rounded-[3px] mb-3"
                style={{ borderColor: 'var(--border)', background: 'var(--bg-soft)', color: 'var(--text-faint)' }}
              >
                <Megaphone className="h-5 w-5" strokeWidth={1.6} />
              </div>
              <p className="text-[13px]" style={{ color: 'var(--text-faint)' }}>
                暂时没有公告。
              </p>
            </div>
          )
        )}
      </main>

      <Modal open={open} title="发布系统公告" onClose={() => setOpen(false)}>
        <form onSubmit={handleCreate} className="space-y-4">
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
              公告标题
            </label>
            <input
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              required
              placeholder="例如：香港节点内核转发升级通知"
              className="af-input"
            />
          </div>
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
              正文内容
            </label>
            <textarea
              rows={5}
              value={content}
              onChange={(e) => setContent(e.target.value)}
              required
              placeholder="输入公告内容..."
              className="af-input !h-auto py-2.5"
            />
          </div>
          <label className="flex items-center gap-2 text-[12.5px] cursor-pointer">
            <input
              type="checkbox"
              checked={pinned}
              onChange={(e) => setPinned(e.target.checked)}
              className="accent-[#34433e]"
            />
            置顶显示
          </label>
          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => setOpen(false)} className="af-btn af-btn-outline">
              取消
            </button>
            <button type="submit" className="af-btn af-btn-lime">
              发布
            </button>
          </div>
        </form>
      </Modal>
    </>
  );
};
