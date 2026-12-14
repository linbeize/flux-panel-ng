import React, { useEffect, useState } from 'react';
import {
  Check,
  Copy,
  Download,
  Edit2,
  Pause,
  Play,
  Plus,
  Search,
  Trash2,
  Upload,
  Zap,
} from 'lucide-react';
import { apiFetch, formatBytes, formatSpeed } from '../api';
import { confirmDialog, toast } from '../components/Feedback';
import { Modal } from '../components/Modal';
import { Select } from '../components/Select';
import { Topbar } from '../components/Topbar';
import { DiagnoseResult, Forward, Tunnel } from '../types';
import { ThemeMode } from '../App';

interface Props {
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
}

export const ForwardsPage: React.FC<Props> = ({ topbar }) => {
  const [forwards, setForwards] = useState<Forward[]>([]);
  const [tunnels, setTunnels] = useState<Tunnel[]>([]);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [query, setQuery] = useState('');
  const [nodeNames, setNodeNames] = useState<Record<number, string>>({});
  const [nodeIPs, setNodeIPs] = useState<Record<number, string>>({});
  // Entry address shown to users: node IP (IPv6 bracketed) + listen port
  // A node may list several addresses (comma / space / newline separated).
  const entryAddrs = (f: Forward): string[] => {
    const raw = nodeIPs[tunnelById(f.tunnel_id)?.in_node_id ?? 0] || '';
    const hosts = raw.split(/[\s,;，；]+/).filter(Boolean);
    return (hosts.length ? hosts : ['']).map((ip) => {
      const host = ip.includes(':') && !ip.startsWith('[') ? `[${ip}]` : ip;
      return `${host}:${f.in_port}`;
    });
  };
  const nodeNameOf = (id: number) => nodeNames[id] || `#${id}`;
  const [copiedId, setCopiedId] = useState<string>('');
  const [latencies, setLatencies] = useState<Record<number, { ok: boolean; text: string }>>({});

  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState<Forward | null>(null);
  const [name, setName] = useState('');
  const [tunnelId, setTunnelId] = useState(0);
  const [mode, setMode] = useState<'direct' | 'tunnel'>('direct');
  const tunnelsOfMode = (m: 'direct' | 'tunnel') => tunnels.filter((t) => (m === 'direct' ? t.type === 1 : t.type === 2));
  const switchMode = (m: 'direct' | 'tunnel') => {
    setMode(m);
    setTunnelId(tunnelsOfMode(m)[0]?.id || 0);
  };
  const [inPort, setInPort] = useState('');
  const [outPort, setOutPort] = useState(0);
  const [remoteAddr, setRemoteAddr] = useState('');
  const [fwdEngine, setFwdEngine] = useState('auto');

  const [importOpen, setImportOpen] = useState(false);
  const [importJSON, setImportJSON] = useState('');

  const [diagOpen, setDiagOpen] = useState(false);
  const [diagTitle, setDiagTitle] = useState('');
  const [diagRes, setDiagRes] = useState<DiagnoseResult | null>(null);
  const [diagLoading, setDiagLoading] = useState(false);

  const load = async () => {
    try {
      const [fData, tData, nData] = await Promise.all([
        apiFetch<Forward[]>('/api/v1/forwards'),
        apiFetch<Tunnel[]>('/api/v1/tunnels'),
        apiFetch<{ id: number; name: string; server_ip: string }[]>('/api/v1/nodes'),
      ]);
      setForwards(fData || []);
      setTunnels(tData || []);
      setNodeNames(Object.fromEntries((nData || []).map((n) => [n.id, n.name])));
      setNodeIPs(Object.fromEntries((nData || []).map((n) => [n.id, n.server_ip])));
    } catch (err: any) {
      setError(err.message);
    }
  };

  useEffect(() => {
    load();
    const timer = setInterval(load, 8000);
    return () => clearInterval(timer);
  }, []);

  const tunnelById = (id: number) => tunnels.find((t) => t.id === id);

  const filtered = forwards.filter((f) => {
    if (!query.trim()) return true;
    const q = query.trim().toLowerCase();
    return (
      f.name.toLowerCase().includes(q) ||
      String(f.in_port).includes(q) ||
      entryAddrs(f).some((a) => a.toLowerCase().includes(q)) ||
      f.remote_addr.toLowerCase().includes(q)
    );
  });

  const copyTarget = (key: string, val: string) => {
    navigator.clipboard.writeText(val);
    setCopiedId(key);
    toast('已复制到剪贴板', 'ok');
    setTimeout(() => setCopiedId(''), 1200);
  };

  const openCreate = () => {
    setEditing(null);
    setName('');
    const firstMode: 'direct' | 'tunnel' = tunnelsOfMode('direct').length > 0 ? 'direct' : 'tunnel';
    setMode(firstMode);
    setTunnelId(tunnelsOfMode(firstMode)[0]?.id || 0);
    setInPort('');
    setOutPort(0);
    setRemoteAddr('');
    setFwdEngine('auto');
    setOpen(true);
  };

  const openClone = (f: Forward) => {
    setEditing(null);
    setName(`${f.name} (副本)`);
    setMode(tunnelById(f.tunnel_id)?.type === 2 ? 'tunnel' : 'direct');
    setTunnelId(f.tunnel_id);
    setInPort('');
    setOutPort(0);
    setRemoteAddr(f.remote_addr);
    setFwdEngine(f.engine || tunnelById(f.tunnel_id)?.engine || 'auto');
    setOpen(true);
  };

  const openEdit = (f: Forward) => {
    setEditing(f);
    setName(f.name);
    setMode(tunnelById(f.tunnel_id)?.type === 2 ? 'tunnel' : 'direct');
    setTunnelId(f.tunnel_id);
    setInPort(String(f.in_port));
    setOutPort(f.out_port);
    setRemoteAddr(f.remote_addr);
    setFwdEngine(f.engine || tunnelById(f.tunnel_id)?.engine || 'auto');
    setOpen(true);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    try {
      const parsedPort = inPort.trim() === '' ? 0 : Number(inPort);
      const body = JSON.stringify({
        name,
        tunnel_id: Number(tunnelId),
        in_port: parsedPort,
        out_port: Number(outPort),
        remote_addr: remoteAddr,
        engine: selectedTunnel?.type === 2 ? '' : fwdEngine || 'auto',
      });
      if (editing) {
        await apiFetch(`/api/v1/forwards/${editing.id}`, { method: 'PUT', body });
        toast('转发规则已更新', 'ok');
      } else {
        await apiFetch('/api/v1/forwards', { method: 'POST', body });
        toast('转发规则已创建', 'ok');
      }
      setOpen(false);
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleExport = async () => {
    setError('');
    try {
      const items = await apiFetch<any[]>('/api/v1/forwards/export');
      const blob = new Blob([JSON.stringify(items, null, 2)], { type: 'application/json' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `flux-forwards-${new Date().toISOString().slice(0, 10)}.json`;
      a.click();
      URL.revokeObjectURL(url);
      toast(`已导出 ${items.length} 条转发规则`, 'ok');
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleImport = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setNotice('');
    try {
      const parsed = JSON.parse(importJSON);
      const res = await apiFetch<{ created: number; failed: number; errors?: string[] }>(
        '/api/v1/forwards/import',
        {
          method: 'POST',
          body: JSON.stringify(parsed),
        }
      );
      setImportOpen(false);
      setImportJSON('');
      toast(`批量导入完成：成功 ${res.created} 条，失败 ${res.failed} 条`, res.failed > 0 ? 'info' : 'ok');
      await load();
    } catch (err: any) {
      setError(err.message || 'JSON 格式错误');
    }
  };

  const handleToggle = async (id: number) => {
    setError('');
    try {
      await apiFetch(`/api/v1/forwards/${id}/toggle`, { method: 'POST' });
      toast('规则状态已切换', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleDelete = async (id: number) => {
    const ok = await confirmDialog({
      title: '删除转发规则',
      message: '确认删除该转发规则？删除后节点上的端口监听将立即停止。',
      confirmText: '确认删除',
      danger: true,
    });
    if (!ok) return;
    setError('');
    try {
      await apiFetch(`/api/v1/forwards/${id}`, { method: 'DELETE' });
      toast('转发规则已删除', 'ok');
      await load();
    } catch (err: any) {
      setError(err.message);
    }
  };

  const handleDiagnose = async (f: Forward) => {
    setDiagTitle(`连通性诊断 · ${f.name}`);
    setDiagRes(null);
    setDiagLoading(true);
    setDiagOpen(true);
    try {
      const res = await apiFetch<DiagnoseResult>(`/api/v1/forwards/${f.id}/diagnose`, {
        method: 'POST',
      });
      setDiagRes(res);
      // One entry per hop (first target of each segment); tunnels show both hops and the total.
      const hops = ['entry_exit', 'exit_target', 'entry_target']
        .map((seg) => res.results?.find((r) => r.segment === seg))
        .filter((r): r is NonNullable<typeof r> => Boolean(r));
      const hopList = hops.length > 0 ? hops : res.results?.slice(0, 1) || [];
      if (hopList.length > 0) {
        const bad = hopList.find((r) => !r.reachable);
        const text = bad
          ? `${bad.label || '目标'}不可达`
          : hopList.length === 1
            ? `TCP ${hopList[0].latency_ms.toFixed(1)} ms`
            : `${hopList.map((r) => r.latency_ms.toFixed(0)).join(' + ')} = ${hopList
                .reduce((sum, r) => sum + r.latency_ms, 0)
                .toFixed(0)} ms`;
        setLatencies((prev) => ({ ...prev, [f.id]: { ok: !bad, text } }));
      }
    } catch (err: any) {
      setLatencies((prev) => ({ ...prev, [f.id]: { ok: false, text: '失败' } }));
      setDiagRes({
        checked_at: new Date().toISOString(),
        results: [{ target: f.remote_addr, reachable: false, latency_ms: 0, error: err.message }],
      });
    } finally {
      setDiagLoading(false);
    }
  };

  const selectedTunnel = tunnelById(tunnelId);

  return (
    <>
      <Topbar
        title="转发规则"
        subtitle="创建、导入导出、启停并实时监测转发速率与连通性延迟"
        actions={
          <button onClick={openCreate} className="af-btn af-btn-lime">
            <Plus className="h-3.5 w-3.5" /> 新建规则
          </button>
        }
        {...topbar}
      />

      <main className="flex-1 px-3.5 sm:px-5 md:px-10 py-5 md:py-6 space-y-4 max-w-[1760px] w-full mx-auto">
        {notice && <div className="af-alert">{notice}</div>}
        {error && <div className="af-alert err">{error}</div>}

        {/* Toolbar card */}
        <div className="af-card px-4 py-2.5 flex flex-wrap items-center justify-between gap-3">
          <div className="relative flex-1 min-w-[200px] max-w-xs">
            <Search
              className="h-3.5 w-3.5 absolute left-3 top-1/2 -translate-y-1/2"
              style={{ color: 'var(--text-faint)' }}
            />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索规则名称、端口或目标..."
              className="af-input h-[32px] pl-9 text-[12.5px]"
            />
          </div>

          <div className="flex items-center gap-2">
            <span className="mono text-[12px] tnum mr-1" style={{ color: 'var(--text-faint)' }}>
              共 {filtered.length} 条
            </span>
            <button onClick={() => setImportOpen(true)} className="af-btn af-btn-outline af-btn-sm">
              <Upload className="h-3.5 w-3.5" /> 导入…
            </button>
            <button onClick={handleExport} className="af-btn af-btn-outline af-btn-sm">
              <Download className="h-3.5 w-3.5" /> 导出
            </button>
          </div>
        </div>

        {/* Mobile Card View */}
        <div className="md:hidden space-y-3">
          {filtered.map((f) => {
            const tun = tunnelById(f.tunnel_id);
            const lat = latencies[f.id];
            return (
              <div key={f.id} className="af-card p-4 space-y-3">
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="font-semibold text-[14px] truncate">{f.name}</span>
                      <span className={`af-badge ${tun?.type === 2 ? 'warn' : 'slate'}`}>
                        {tun?.type === 2 ? (tun.fec_enabled ? 'FEC 隧道' : 'TLS 隧道') : '直连'}
                      </span>
                    </div>
                    <div className="mono text-[11px] uppercase mt-1" style={{ color: 'var(--text-faint)' }}>
                      {tun ? tun.protocol : 'tcp'} · {tun ? (tun.type === 2 ? 'userspace' : f.engine || tun.engine) : '-'}
                    </div>
                  </div>
                  <span className={`af-badge shrink-0 ${f.status === 1 ? 'ok' : 'warn'}`}>
                    <span className="af-dot" />
                    {f.status === 1 ? '启用' : '暂停'}
                  </span>
                </div>

                <div className="space-y-1.5 pt-2 border-t text-[12px]" style={{ borderColor: 'var(--border-soft)' }}>
                  <div className="flex items-start justify-between gap-2">
                    <span className="shrink-0" style={{ color: 'var(--text-faint)' }}>入口</span>
                    <button
                      type="button"
                      onClick={() => copyTarget(`mp-${f.id}`, entryAddrs(f).join('\n'))}
                      className="mono font-semibold tnum text-right inline-flex items-start gap-1 hover:underline cursor-pointer"
                    >
                      <span className="flex flex-col items-end">
                        {entryAddrs(f).map((a) => (
                          <span key={a}>{a}</span>
                        ))}
                      </span>
                      <Copy className="h-3 w-3 mt-0.5 opacity-60 shrink-0" />
                    </button>
                  </div>
                  <div className="flex items-start justify-between gap-2">
                    <span className="shrink-0" style={{ color: 'var(--text-faint)' }}>目标</span>
                    <button
                      type="button"
                      onClick={() => copyTarget(`mt-${f.id}`, f.remote_addr)}
                      className="mono tnum text-right inline-flex items-center gap-1 hover:underline cursor-pointer break-all"
                      style={{ color: 'var(--text-dim)' }}
                    >
                      <span>{f.remote_addr}</span>
                      <Copy className="h-3 w-3 opacity-60 shrink-0" />
                    </button>
                  </div>
                </div>

                <div className="flex items-center justify-between gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
                  <div className="mono text-[11px] tnum">
                    <div style={{ color: 'var(--ok)' }}>↓ {formatSpeed(f.in_bps || 0)} · {formatBytes(f.in_flow)}</div>
                    <div style={{ color: 'var(--text-dim)' }}>↑ {formatSpeed(f.out_bps || 0)} · {formatBytes(f.out_flow)}</div>
                  </div>
                  <div className="inline-flex items-center gap-1 shrink-0">
                    <button
                      type="button"
                      onClick={() => handleDiagnose(f)}
                      className={`af-badge cursor-pointer ${lat ? (lat.ok ? 'ok' : 'err') : ''}`}
                    >
                      <Zap className="h-3 w-3" />
                      {lat ? lat.text : '测速'}
                    </button>
                    <button onClick={() => handleToggle(f.id)} className="af-icon-btn" title={f.status === 1 ? '暂停' : '启用'}>
                      {f.status === 1 ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
                    </button>
                    <button onClick={() => openEdit(f)} className="af-icon-btn" title="编辑">
                      <Edit2 className="h-3.5 w-3.5" />
                    </button>
                    <button onClick={() => openClone(f)} className="af-icon-btn" title="复制规则">
                      <Copy className="h-3.5 w-3.5" />
                    </button>
                    <button onClick={() => handleDelete(f.id)} className="af-icon-btn af-icon-btn-err" title="删除">
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </div>
              </div>
            );
          })}
          {filtered.length === 0 && (
            <div className="af-card py-10 text-center text-[13px]" style={{ color: 'var(--text-faint)' }}>
              暂无匹配的转发规则，点击右上角「新建规则」或「导入…」开始使用。
            </div>
          )}
        </div>

        {/* Dense Table (Desktop) */}
        <div className="hidden md:block af-table-wrap">
          <table className="af-table">
            <thead>
              <tr>
                <th>规则 / 协议</th>
                <th>隧道 / 引擎</th>
                <th>入口地址</th>
                <th>目标地址</th>
                <th>实时速率 / 累计</th>
                <th>探测</th>
                <th>状态</th>
                <th className="text-right">操作</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((f) => {
                const tun = tunnelById(f.tunnel_id);
                const lat = latencies[f.id];
                const copyKey = `t-${f.id}`;
                return (
                  <tr key={f.id} className={f.status === 1 ? 'rs-ok' : 'rs-off'}>
                    <td>
                      <div className="font-semibold text-[13px]">{f.name}</div>
                      <div className="mono text-[11px] uppercase mt-0.5" style={{ color: 'var(--text-faint)' }}>
                        {tun ? tun.protocol : 'tcp'}
                      </div>
                    </td>
                    <td>
                      <div className="flex items-center gap-1.5">
                        <span className={`af-badge ${tun?.type === 2 ? 'warn' : 'slate'}`}>
                          {tun?.type === 2 ? (tun.fec_enabled ? 'FEC 隧道' : 'TLS 隧道') : '直连'}
                        </span>
                        <span className="mono text-[11.5px]" style={{ color: 'var(--text-dim)' }}>
                          {tun ? (tun.type === 2 ? 'userspace' : f.engine || tun.engine) : '-'}
                        </span>
                      </div>
                    </td>
                    <td>
                      <button
                        type="button"
                        onClick={() => copyTarget(`p-${f.id}`, entryAddrs(f).join('\n'))}
                        className="mono text-[12.5px] font-semibold tnum hover:underline cursor-pointer text-left"
                        title="点击复制入口地址（多个地址将逐行复制）"
                      >
                        {copiedId === `p-${f.id}` ? (
                          '已复制'
                        ) : (
                          <span className="flex flex-col gap-0.5">
                            {entryAddrs(f).map((a) => (
                              <span key={a}>{a}</span>
                            ))}
                          </span>
                        )}
                      </button>
                    </td>
                    <td>
                      <button
                        type="button"
                        onClick={() => copyTarget(copyKey, f.remote_addr)}
                        className="mono text-[12px] hover:underline cursor-pointer inline-flex items-center gap-1"
                        style={{ color: 'var(--text-dim)' }}
                        title="点击复制目标地址"
                      >
                        {copiedId === copyKey ? (
                          <span style={{ color: 'var(--ok)' }} className="inline-flex items-center gap-1">
                            <Check className="h-3 w-3" /> 已复制
                          </span>
                        ) : (
                          f.remote_addr
                        )}
                      </button>
                    </td>
                    <td>
                      <div className="mono text-[11.5px] tnum space-y-0.5">
                        <div style={{ color: 'var(--ok)' }}>
                          ↓ {formatSpeed(f.in_bps || 0)} · {formatBytes(f.in_flow)}
                        </div>
                        <div style={{ color: 'var(--text-dim)' }}>
                          ↑ {formatSpeed(f.out_bps || 0)} · {formatBytes(f.out_flow)}
                        </div>
                      </div>
                    </td>
                    <td>
                      <button
                        type="button"
                        onClick={() => handleDiagnose(f)}
                        className={`af-badge cursor-pointer transition ${
                          lat ? (lat.ok ? 'ok' : 'err') : ''
                        }`}
                        title="点击执行延迟探测"
                      >
                        <Zap className="h-3 w-3" />
                        {lat ? lat.text : '检测'}
                      </button>
                    </td>
                    <td>
                      <span className={`af-badge ${f.status === 1 ? 'ok' : 'warn'}`}>
                        <span className="af-dot" />
                        {f.status === 1 ? '启用' : '暂停'}
                      </span>
                    </td>
                    <td className="text-right whitespace-nowrap">
                      <button
                        onClick={() => handleToggle(f.id)}
                        className="af-icon-btn"
                        title={f.status === 1 ? '暂停' : '启用'}
                      >
                        {f.status === 1 ? <Pause className="h-3.5 w-3.5" /> : <Play className="h-3.5 w-3.5" />}
                      </button>
                      <button onClick={() => openEdit(f)} className="af-icon-btn" title="编辑">
                        <Edit2 className="h-3.5 w-3.5" />
                      </button>
                      <button onClick={() => openClone(f)} className="af-icon-btn" title="复制规则">
                        <Copy className="h-3.5 w-3.5" />
                      </button>
                      <button
                        onClick={() => handleDelete(f.id)}
                        className="af-icon-btn af-icon-btn-err"
                        title="删除"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </td>
                  </tr>
                );
              })}
              {filtered.length === 0 && (
                <tr>
                  <td colSpan={8} className="py-10 text-center" style={{ color: 'var(--text-faint)' }}>
                    暂无匹配的转发规则，点击右上角「新建规则」或「导入…」开始使用。
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </main>

      <Modal open={open} title={editing ? '编辑规则' : '新建规则'} onClose={() => setOpen(false)}>
        <form onSubmit={handleSave} className="space-y-4">
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
              规则名称
            </label>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
              placeholder="例如：东京落地端口"
              className="af-input"
            />
          </div>
          <div>
            <div className="flex items-center justify-between mb-1">
              <label className="block text-[12px] font-medium" style={{ color: 'var(--text-dim)' }}>
                转发方式
              </label>
              <div className="af-seg">
                <button type="button" className={mode === 'direct' ? 'active' : ''} onClick={() => switchMode('direct')}>
                  直连
                </button>
                <button type="button" className={mode === 'tunnel' ? 'active' : ''} onClick={() => switchMode('tunnel')}>
                  隧道
                </button>
              </div>
            </div>
            <Select
              value={tunnelId}
              onChange={(v) => setTunnelId(Number(v))}
              options={tunnelsOfMode(mode).map((t) => ({
                value: t.id,
                label:
                  mode === 'direct'
                    ? `${nodeNameOf(t.in_node_id)} (直连)`
                    : `${t.name} · ${nodeNameOf(t.in_node_id)} → ${nodeNameOf(t.out_node_id)}${t.fec_enabled ? ' · FEC' : ''}`,
              }))}
            />
            {tunnelsOfMode(mode).length === 0 && (
              <div className="text-[11.5px] mt-1" style={{ color: 'var(--text-faint)' }}>
                {mode === 'direct' ? '暂无可用节点，请联系管理员授权' : '暂无可用隧道（需入口与出口节点均已授权）'}
              </div>
            )}
          </div>
          {selectedTunnel?.type !== 2 && (
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                转发引擎
              </label>
              <Select
                value={fwdEngine}
                onChange={(v) => setFwdEngine(String(v))}
                options={[
                  { value: 'auto', label: 'auto (优先 nftables 内核)' },
                  { value: 'nftables', label: 'nftables (Linux 内核 DNAT)' },
                  { value: 'userspace', label: 'userspace (纯 Go 用户态)' },
                  { value: 'ebpf', label: 'ebpf (预留 TC-BPF 接口)' },
                ]}
              />
            </div>
          )}
          <div className={`grid gap-3 ${selectedTunnel?.type === 2 && !selectedTunnel?.mux ? 'grid-cols-2' : 'grid-cols-1'}`}>
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                入口监听端口
              </label>
              <input
                type="number"
                value={inPort}
                onChange={(e) => setInPort(e.target.value)}
                min={1}
                max={65535}
                required={Boolean(editing)}
                placeholder="留空则自动随机分配端口"
                className="af-input mono tnum"
              />
            </div>
            {selectedTunnel?.type === 2 && !selectedTunnel?.mux && (
              <div>
                <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                  出口隧道端口 (0 自动分配)
                </label>
                <input
                  type="number"
                  value={outPort}
                  onChange={(e) => setOutPort(Number(e.target.value))}
                  min={0}
                  max={65535}
                  className="af-input mono tnum"
                />
              </div>
            )}
          </div>
          <div>
            <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
              目标地址 (host:port，用户态支持逗号分隔多个)
            </label>
            <input
              value={remoteAddr}
              onChange={(e) => setRemoteAddr(e.target.value)}
              required
              placeholder="203.0.113.10:443"
              className="af-input mono"
            />
          </div>
          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => setOpen(false)} className="af-btn af-btn-outline">
              取消
            </button>
            <button type="submit" className="af-btn af-btn-lime">
              保存并下发
            </button>
          </div>
        </form>
      </Modal>

      <Modal open={importOpen} title="批量导入规则 (JSON)" onClose={() => setImportOpen(false)} maxWidth="max-w-xl">
        <form onSubmit={handleImport} className="space-y-4">
          <div className="text-[12px]" style={{ color: 'var(--text-dim)' }}>
            粘贴从「导出」获取的 JSON 数组，例如：
            <code className="mono text-[11px] block mt-1 p-2 border rounded-[2px]" style={{ background: 'var(--bg-soft)', borderColor: 'var(--border-soft)' }}>
              {`[{"name":"示例规则","tunnel_id":1,"in_port":10080,"remote_addr":"1.2.3.4:443"}]`}
            </code>
          </div>
          <textarea
            rows={7}
            value={importJSON}
            onChange={(e) => setImportJSON(e.target.value)}
            required
            placeholder='[{"name": "...", "tunnel_id": 1, "in_port": 10080, "remote_addr": "1.2.3.4:443"}]'
            className="af-input !h-auto py-2.5 mono text-[12px]"
          />
          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => setImportOpen(false)} className="af-btn af-btn-outline">
              取消
            </button>
            <button type="submit" className="af-btn af-btn-lime">
              开始导入
            </button>
          </div>
        </form>
      </Modal>

      <Modal open={diagOpen} title={diagTitle} onClose={() => setDiagOpen(false)}>
        {diagLoading ? (
          <div className="py-6 text-center text-[12.5px]" style={{ color: 'var(--text-faint)' }}>
            正在通过节点探测目标连通性...
          </div>
        ) : (
          <div className="space-y-2">
            {diagRes?.results.map((r, i) => (
              <div
                key={i}
                className="flex items-center justify-between p-3 border rounded-[3px] text-[12.5px]"
                style={{ background: 'var(--bg-soft)', borderColor: 'var(--border)' }}
              >
                <span className="flex flex-col min-w-0">
                  {r.label && <span className="text-[11.5px]" style={{ color: 'var(--text-faint)' }}>{r.label}</span>}
                  <span className="mono truncate">{r.target}</span>
                  {r.note && <span className="text-[11px]" style={{ color: 'var(--text-faint)' }}>{r.note}</span>}
                </span>
                {r.reachable ? (
                  <span className="af-badge ok mono tnum">{r.latency_ms.toFixed(2)} ms</span>
                ) : (
                  <span className="af-badge err max-w-xs truncate">{r.error || '不可达'}</span>
                )}
              </div>
            ))}
          </div>
        )}
      </Modal>
    </>
  );
};
