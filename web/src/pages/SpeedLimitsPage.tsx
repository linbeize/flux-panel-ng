import React, { useEffect, useState } from 'react';
import { Plus, Trash2 } from 'lucide-react';
import { apiFetch } from '../api';
import { confirmDialog, toast } from '../components/Feedback';
import { Modal } from '../components/Modal';
import { Topbar } from '../components/Topbar';
import { SpeedLimit } from '../types';
import { ThemeMode } from '../App';

interface Props {
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
}

export const SpeedLimitsPage: React.FC<Props> = ({ topbar }) => {
  const [items, setItems] = useState<SpeedLimit[]>([]);
  const [open, setOpen] = useState(false);
  const [name, setName] = useState('');
  const [mbps, setMbps] = useState(100);
  const [error, setError] = useState('');

  const load = async () => {
    try {
      const data = await apiFetch<SpeedLimit[]>('/api/v1/speed-limits');
      setItems(data || []);
    } catch (err: any) {
      setError(err.message);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      await apiFetch('/api/v1/speed-limits', {
        method: 'POST',
        body: JSON.stringify({ name, speed_mbps: Number(mbps) }),
      });
      setOpen(false);
      setName('');
      toast('限速策略已创建', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleDelete = async (id: number) => {
    const ok = await confirmDialog({
      title: '删除限速策略',
      message: '确认删除该限速策略？',
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/speed-limits/${id}`, { method: 'DELETE' });
      toast('限速策略已删除', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  return (
    <>
      <Topbar
        title="限速策略"
        subtitle="内核转发引擎通过 Linux tc HTB 限速，用户态引擎通过令牌桶精确限速"
        actions={
          <button onClick={() => setOpen(true)} className="af-btn af-btn-lime">
            <Plus className="h-3.5 w-3.5" /> 新建策略
          </button>
        }
        {...topbar}
      />

      <main className="flex-1 px-5 md:px-10 py-6 space-y-4 max-w-[1760px] w-full mx-auto">
        {error && <div className="af-alert err">{error}</div>}

        <div className="af-table-wrap">
          <table className="af-table">
            <thead>
              <tr>
                <th>策略名称</th>
                <th>带宽上限</th>
                <th>状态</th>
                <th className="text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {items.map((item) => (
                <tr key={item.id} className="rs-ok">
                  <td className="font-semibold text-[13px]">{item.name}</td>
                  <td className="mono text-[13px] font-semibold tnum">{item.speed_mbps} Mbps</td>
                  <td>
                    <span className="af-badge ok">
                      <span className="af-dot" /> 生效
                    </span>
                  </td>
                  <td className="text-right">
                    <button
                      onClick={() => handleDelete(item.id)}
                      className="af-icon-btn af-icon-btn-err"
                      title="删除"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </td>
                </tr>
              ))}
              {items.length === 0 && (
                <tr>
                  <td colSpan={4} className="py-10 text-center" style={{ color: 'var(--text-faint)' }}>
                    暂无限速策略
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </main>

      <Modal open={open} title="新建限速策略" onClose={() => setOpen(false)}>
        <form onSubmit={handleCreate} className="space-y-4">
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
              策略名称
            </label>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              placeholder="例如：标准 100Mbps"
              className="af-input"
            />
          </div>
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
              带宽上限 (Mbps)
            </label>
            <input
              type="number"
              min={1}
              value={mbps}
              onChange={(e) => setMbps(Number(e.target.value))}
              required
              className="af-input mono tnum"
            />
          </div>
          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => setOpen(false)} className="af-btn af-btn-outline">
              取消
            </button>
            <button type="submit" className="af-btn af-btn-lime">
              创建
            </button>
          </div>
        </form>
      </Modal>
    </>
  );
};
