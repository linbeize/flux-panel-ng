import React, { useEffect, useState } from 'react';
import { Check, Copy, Edit2, Plus, Route, Terminal, Trash2 } from 'lucide-react';
import { apiFetch, formatBytes, formatUptime } from '../api';
import { confirmDialog, toast } from '../components/Feedback';
import { Modal } from '../components/Modal';
import { TableSkeleton } from '../components/Loading';
import { Topbar } from '../components/Topbar';
import { NodeItem } from '../types';
import { ThemeMode } from '../App';

interface Props {
  isAdmin: boolean;
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
  onOpenTraceroute: (nodeId: number) => void;
}

export const NodesPage: React.FC<Props> = ({ isAdmin, topbar, onOpenTraceroute }) => {
  const [nodes, setNodes] = useState<NodeItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  const [editOpen, setEditOpen] = useState(false);
  const [editing, setEditing] = useState<NodeItem | null>(null);
  const [name, setName] = useState('');
  const [serverIP, setServerIP] = useState('');
  const [portStart, setPortStart] = useState(10000);
  const [portEnd, setPortEnd] = useState(65000);

  const [installOpen, setInstallOpen] = useState(false);
  const [installInfo, setInstallInfo] = useState<{
    one_click: string;
    uninstall: string;
    command: string;
    systemd: string;
    secret: string;
  } | null>(null);
  const [copiedKey, setCopiedKey] = useState('');

  const load = async () => {
    setLoading(true);
    try {
      const data = await apiFetch<NodeItem[]>('/api/v1/nodes');
      setNodes(data || []);
    } catch (err: any) {
      setError(err.message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const openCreate = () => {
    setEditing(null);
    setName('');
    setServerIP('');
    setPortStart(10000);
    setPortEnd(65000);
    setEditOpen(true);
  };

  const openEdit = (n: NodeItem) => {
    setEditing(n);
    setName(n.name);
    setServerIP(n.server_ip);
    setPortStart(n.port_start);
    setPortEnd(n.port_end);
    setEditOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      const body = JSON.stringify({
        name,
        server_ip: serverIP,
        port_start: Number(portStart),
        port_end: Number(portEnd),
      });
      if (editing) {
        await apiFetch(`/api/v1/nodes/${editing.id}`, { method: 'PUT', body });
        toast('节点已更新', 'ok');
      } else {
        await apiFetch('/api/v1/nodes', { method: 'POST', body });
        toast('节点已添加', 'ok');
      }
      setEditOpen(false);
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleDelete = async (id: number) => {
    const ok = await confirmDialog({
      title: '删除节点',
      message: '确认删除该节点？相关直连转发若存在需先清理。',
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    try {
      await apiFetch(`/api/v1/nodes/${id}`, { method: 'DELETE' });
      toast('节点已删除', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const openInstall = async (id: number) => {
    try {
      const info = await apiFetch<{
        one_click: string;
        uninstall: string;
        command: string;
        systemd: string;
        secret: string;
      }>(`/api/v1/nodes/${id}/install`);
      setInstallInfo(info);
      setInstallOpen(true);
    } catch (err: any) {
      setError(err.message);
    }
  };

  const copyText = (key: string, text: string) => {
    navigator.clipboard.writeText(text);
    setCopiedKey(key);
    toast('已复制到剪贴板', 'ok');
    setTimeout(() => setCopiedKey(''), 1500);
  };

  return (
    <>
      <Topbar
        title="节点"
        subtitle="管理转发节点并实时检测内核引擎（nftables / tc / eBPF BTF / userspace）就绪状态"
        actions={
          isAdmin ? (
            <button onClick={openCreate} className="af-btn af-btn-lime">
              <Plus className="h-3.5 w-3.5" /> 添加节点
            </button>
          ) : null
        }
        {...topbar}
      />

      <main className="flex-1 px-3.5 sm:px-5 md:px-10 py-5 md:py-6 space-y-4 max-w-[1760px] w-full mx-auto">
        {error && <div className="af-alert err">{error}</div>}

        {/* Mobile Card View */}
        <div className="md:hidden space-y-3">
          {nodes.map((n) => (
            <div key={n.id} className="af-card p-4 space-y-3">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className={`af-badge ${n.status === 1 ? 'ok' : ''}`}>
                      <span className="af-dot" />
                      {n.status === 1 ? '在线' : '离线'}
                    </span>
                    <span className="font-semibold text-[14px] truncate">{n.name}</span>
                  </div>
                  <div className="mono text-[11px] mt-1" style={{ color: 'var(--text-faint)' }}>
                    #{n.id} · {n.version || '未连接'} · 端口 {n.port_start}-{n.port_end}
                  </div>
                </div>
              </div>

              <div className="mono text-[12px] space-y-0.5 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
                {n.server_ip.split(/[\s,;，；]+/).filter(Boolean).map((a) => (
                  <div key={a}>{a}</div>
                ))}
              </div>

              <div className="flex flex-wrap gap-1.5">
                {n.status === 1 ? (
                  <>
                    <span className={`af-badge ${n.nftables_ready ? 'ok' : ''}`}>nftables</span>
                    <span className={`af-badge ${n.tc_ready ? 'ok' : ''}`}>tc 限速</span>
                    <span className={`af-badge ${n.ebpf_ready ? 'ok' : ''}`}>eBPF BTF</span>
                    <span className="af-badge slate">userspace</span>
                  </>
                ) : (
                  <span className="af-badge">离线未上报能力</span>
                )}
              </div>

              <div className="flex items-center justify-between gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
                <span className="mono text-[11px] tnum truncate" style={{ color: 'var(--text-faint)' }}>
                  {n.os ? `${n.os}/${n.arch}` : '-'} · 内存 {n.mem_total_bytes ? formatBytes(n.mem_used_bytes) : '-'}
                </span>
                <div className="inline-flex items-center gap-1 shrink-0">
                  <button
                    onClick={() => onOpenTraceroute(n.id)}
                    disabled={n.status !== 1}
                    className="af-btn af-btn-outline af-btn-sm disabled:opacity-45"
                  >
                    <Route className="h-3.5 w-3.5" /> 测速
                  </button>
                  {isAdmin && (
                    <>
                      <button onClick={() => openInstall(n.id)} className="af-btn af-btn-outline af-btn-sm">
                        <Terminal className="h-3.5 w-3.5" /> 部署
                      </button>
                      <button onClick={() => openEdit(n)} className="af-icon-btn" title="编辑">
                        <Edit2 className="h-3.5 w-3.5" />
                      </button>
                      <button onClick={() => handleDelete(n.id)} className="af-icon-btn af-icon-btn-err" title="删除">
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </>
                  )}
                </div>
              </div>
            </div>
          ))}
          {!loading && nodes.length === 0 && (
            <div className="af-card py-10 text-center text-[13px]" style={{ color: 'var(--text-faint)' }}>
              暂无节点，点击右上角「添加节点」接入一台服务器。
            </div>
          )}
        </div>

        {/* Desktop Table View */}
        <div className="hidden md:block af-table-wrap">
          <table className="af-table">
            <thead>
              <tr>
                <th>节点</th>
                <th>地址 / 端口范围</th>
                <th>内核转发能力</th>
                <th>系统资源</th>
                <th>状态</th>
                <th className="text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {nodes.map((n) => (
                <tr key={n.id} className={n.status === 1 ? 'rs-ok' : 'rs-off'}>
                  <td>
                    <div className="font-semibold text-[13px]">{n.name}</div>
                    <div className="mono text-[11px] mt-0.5" style={{ color: 'var(--text-faint)' }}>
                      #{n.id} · {n.version || '未连接'}
                    </div>
                  </td>
                  <td>
                    <div className="mono text-[12.5px] space-y-0.5">
                      {n.server_ip.split(/[\s,;，；]+/).filter(Boolean).map((a) => (
                        <div key={a}>{a}</div>
                      ))}
                    </div>
                    <div className="mono text-[11px] tnum" style={{ color: 'var(--text-faint)' }}>
                      端口 {n.port_start}-{n.port_end}
                    </div>
                  </td>
                  <td>
                    {n.status === 1 ? (
                      <div className="flex flex-wrap gap-1.5">
                        <span className={`af-badge ${n.nftables_ready ? 'ok' : ''}`}>nftables</span>
                        <span className={`af-badge ${n.tc_ready ? 'ok' : ''}`}>tc 限速</span>
                        <span className={`af-badge ${n.ebpf_ready ? 'ok' : ''}`}>eBPF BTF</span>
                        <span className="af-badge slate">userspace</span>
                      </div>
                    ) : (
                      <span className="af-badge">离线未上报</span>
                    )}
                  </td>
                  <td>
                    <div className="mono text-[12px] tnum">
                      {n.os ? `${n.os}/${n.arch}` : '-'}
                    </div>
                    <div className="mono text-[11px] tnum" style={{ color: 'var(--text-faint)' }}>
                      内存 {n.mem_total_bytes ? formatBytes(n.mem_used_bytes) : '-'} · 运行{' '}
                      {formatUptime(n.uptime_seconds)}
                    </div>
                  </td>
                  <td>
                    <span className={`af-badge ${n.status === 1 ? 'ok' : ''}`}>
                      <span className="af-dot" />
                      {n.status === 1 ? '在线' : '离线'}
                    </span>
                  </td>
                  <td className="text-right whitespace-nowrap">
                    <div className="inline-flex items-center gap-1">
                      <button
                        onClick={() => onOpenTraceroute(n.id)}
                        disabled={n.status !== 1}
                        className="af-btn af-btn-outline af-btn-sm disabled:opacity-45 disabled:cursor-not-allowed"
                        title="跳转到路由测试页"
                      >
                        <Route className="h-3.5 w-3.5" /> 路由测试
                      </button>
                      {isAdmin && (
                        <>
                          <button
                            onClick={() => openInstall(n.id)}
                            className="af-btn af-btn-outline af-btn-sm"
                            title="部署命令"
                          >
                            <Terminal className="h-3.5 w-3.5" /> 部署
                          </button>
                          <button onClick={() => openEdit(n)} className="af-icon-btn" title="编辑">
                            <Edit2 className="h-3.5 w-3.5" />
                          </button>
                          <button
                            onClick={() => handleDelete(n.id)}
                            className="af-icon-btn af-icon-btn-err"
                            title="删除"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
              {loading && nodes.length === 0 && <TableSkeleton cols={6} />}
              {!loading && nodes.length === 0 && (
                <tr>
                  <td colSpan={6} className="py-10 text-center" style={{ color: 'var(--text-faint)' }}>
                    暂无节点，点击右上角「添加节点」创建第一个转发服务器。
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </main>

      <Modal open={editOpen} title={editing ? '编辑节点' : '添加节点'} onClose={() => setEditOpen(false)}>
        <form onSubmit={handleSave} className="space-y-4">
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
              节点名称
            </label>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              placeholder="例如：香港 BGP 入口"
              className="af-input"
            />
          </div>
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
              服务器公网 IP / 域名（多个地址用逗号分隔，第一个用于隧道连接）
            </label>
            <input
              value={serverIP}
              onChange={(e) => setServerIP(e.target.value)}
              required
              placeholder="1.2.3.4, 2001:db8::1"
              className="af-input mono"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                起始端口
              </label>
              <input
                type="number"
                value={portStart}
                onChange={(e) => setPortStart(Number(e.target.value))}
                min={1}
                max={65535}
                className="af-input mono tnum"
              />
            </div>
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                结束端口
              </label>
              <input
                type="number"
                value={portEnd}
                onChange={(e) => setPortEnd(Number(e.target.value))}
                min={1}
                max={65535}
                className="af-input mono tnum"
              />
            </div>
          </div>
          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => setEditOpen(false)} className="af-btn af-btn-outline">
              取消
            </button>
            <button type="submit" className="af-btn af-btn-lime">
              保存
            </button>
          </div>
        </form>
      </Modal>

      <Modal
        open={installOpen}
        title="节点端 (flux-agent) 部署命令"
        onClose={() => setInstallOpen(false)}
        maxWidth="max-w-xl"
      >
        {installInfo && (
          <div className="space-y-4">
            <div>
              <div className="flex items-center justify-between text-[12px] mb-1.5" style={{ color: 'var(--text-dim)' }}>
                <span className="font-semibold" style={{ color: 'var(--text)' }}>
                  一键安装 / 自动迁移旧版 Flux 节点 (推荐)
                </span>
                <button
                  onClick={() => copyText('one_click', installInfo.one_click)}
                  className="af-btn af-btn-ghost af-btn-sm"
                >
                  {copiedKey === 'one_click' ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                  {copiedKey === 'one_click' ? '已复制' : '复制'}
                </button>
              </div>
              <pre
                className="p-3 text-[12px] mono overflow-x-auto border rounded-[3px]"
                style={{ background: 'var(--bg-soft)', borderColor: 'var(--signal)' }}
              >
                {installInfo.one_click}
              </pre>
              <p className="text-[11px] mt-1.5" style={{ color: 'var(--text-faint)' }}>
                自动识别 amd64 / arm64、开启内核转发并注册 systemd；若检测到旧版 gost.service / /etc/gost，会自动备份并停止迁移。
              </p>
            </div>
            <div>
              <div className="flex items-center justify-between text-[12px] mb-1.5" style={{ color: 'var(--text-dim)' }}>
                <span>一键卸载</span>
                <button
                  onClick={() => copyText('uninstall', installInfo.uninstall)}
                  className="af-btn af-btn-ghost af-btn-sm"
                >
                  {copiedKey === 'uninstall' ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                  {copiedKey === 'uninstall' ? '已复制' : '复制'}
                </button>
              </div>
              <pre
                className="p-3 text-[12px] mono overflow-x-auto border rounded-[3px]"
                style={{ background: 'var(--bg-soft)', borderColor: 'var(--border)' }}
              >
                {installInfo.uninstall}
              </pre>
            </div>
            <div>
              <div className="flex items-center justify-between text-[12px] mb-1.5" style={{ color: 'var(--text-dim)' }}>
                <span>直接启动命令</span>
                <button
                  onClick={() => copyText('cmd', installInfo.command)}
                  className="af-btn af-btn-ghost af-btn-sm"
                >
                  {copiedKey === 'cmd' ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                  {copiedKey === 'cmd' ? '已复制' : '复制'}
                </button>
              </div>
              <pre
                className="p-3 text-[12px] mono overflow-x-auto border rounded-[3px]"
                style={{ background: 'var(--bg-soft)', borderColor: 'var(--border)' }}
              >
                {installInfo.command}
              </pre>
            </div>
            <div>
              <div className="flex items-center justify-between text-[12px] mb-1.5" style={{ color: 'var(--text-dim)' }}>
                <span>Systemd 服务配置 (/etc/systemd/system/flux-agent.service)</span>
                <button
                  onClick={() => copyText('sys', installInfo.systemd)}
                  className="af-btn af-btn-ghost af-btn-sm"
                >
                  {copiedKey === 'sys' ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                  {copiedKey === 'sys' ? '已复制' : '复制'}
                </button>
              </div>
              <pre
                className="p-3 text-[12px] mono overflow-x-auto whitespace-pre-wrap border rounded-[3px]"
                style={{ background: 'var(--bg-soft)', borderColor: 'var(--border)' }}
              >
                {installInfo.systemd}
              </pre>
            </div>
          </div>
        )}
      </Modal>
    </>
  );
};
