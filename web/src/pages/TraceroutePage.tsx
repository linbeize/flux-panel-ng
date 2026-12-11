import React, { useEffect, useState } from 'react';
import { Play, Route } from 'lucide-react';
import { apiFetch } from '../api';
import { Select } from '../components/Select';
import { Topbar } from '../components/Topbar';
import { Spinner } from '../components/Loading';
import { NodeItem, TracerouteResult } from '../types';
import { ThemeMode } from '../App';

interface Props {
  initialNodeId?: number;
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
}

const TRACE_PRESETS = [
  { label: '电信 202.97.33.1', target: '202.97.33.1' },
  { label: '联通 219.158.113.1', target: '219.158.113.1' },
  { label: '移动 221.183.55.22', target: '221.183.55.22' },
  { label: 'Cloudflare 1.1.1.1', target: '1.1.1.1' },
  { label: 'Google 8.8.8.8', target: '8.8.8.8' },
];

interface HistoryItem {
  id: number;
  nodeName: string;
  result: TracerouteResult;
}

export const TraceroutePage: React.FC<Props> = ({ initialNodeId, topbar }) => {
  const [nodes, setNodes] = useState<NodeItem[]>([]);
  const [nodeId, setNodeId] = useState<number>(initialNodeId || 0);
  const [protocol, setProtocol] = useState<'icmp' | 'tcp' | 'udp'>('icmp');
  const [port, setPort] = useState<number>(443);
  const [target, setTarget] = useState('1.1.1.1');
  const [maxHops, setMaxHops] = useState<number>(24);

  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [result, setResult] = useState<TracerouteResult | null>(null);
  const [history, setHistory] = useState<HistoryItem[]>([]);

  useEffect(() => {
    apiFetch<NodeItem[]>('/api/v1/nodes')
      .then((list) => {
        const items = list || [];
        setNodes(items);
        if (initialNodeId && items.some((n) => n.id === initialNodeId)) {
          setNodeId(initialNodeId);
        } else {
          const firstOnline = items.find((n) => n.status === 1) || items[0];
          if (firstOnline) setNodeId(firstOnline.id);
        }
      })
      .catch((err: any) => setError(err.message));
  }, [initialNodeId]);

  const selectedNode = nodes.find((n) => n.id === nodeId);

  const runTrace = async (targetOverride?: string) => {
    const t = (targetOverride ?? target).trim();
    if (!t || !nodeId) return;
    setTarget(t);
    setLoading(true);
    setError('');
    try {
      const res = await apiFetch<TracerouteResult>(`/api/v1/nodes/${nodeId}/traceroute`, {
        method: 'POST',
        body: JSON.stringify({
          target: t,
          protocol,
          port: protocol === 'icmp' ? 0 : Number(port) || 443,
          max_hops: Number(maxHops) || 24,
        }),
      });
      setResult(res);
      setHistory((prev) => [
        { id: Date.now(), nodeName: selectedNode?.name || `#${nodeId}`, result: res },
        ...prev.slice(0, 5),
      ]);
    } catch (err: any) {
      setError(err.message || '路由测试失败');
    } finally {
      setLoading(false);
    }
  };

  return (
    <>
      <Topbar
        title="路由测试"
        subtitle="支持 ICMP / TCP / UDP 逐跳路由追踪、ASN 与归属地解析（优先调用节点 nexttrace）"
        {...topbar}
      />

      <main className="flex-1 px-5 md:px-10 py-6 space-y-5 max-w-[1760px] w-full mx-auto">
        {/* Control Card */}
        <form
          onSubmit={(e) => {
            e.preventDefault();
            runTrace();
          }}
          className="af-card p-5 space-y-4"
        >
          <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-[1.1fr_auto_auto_1.4fr_auto] gap-3 items-end">
            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                发起节点
              </label>
              <Select
                value={nodeId}
                onChange={(v) => setNodeId(Number(v))}
                options={nodes.map((n) => ({
                  value: n.id,
                  label: `${n.name} (${n.status === 1 ? '在线' : '离线'})`,
                }))}
                placeholder="选择节点"
              />
            </div>

            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                探测协议
              </label>
              <div className="af-seg h-[38px] items-center">
                {(['icmp', 'tcp', 'udp'] as const).map((p) => (
                  <button
                    key={p}
                    type="button"
                    onClick={() => setProtocol(p)}
                    className={`uppercase h-full ${protocol === p ? 'active' : ''}`}
                  >
                    {p}
                  </button>
                ))}
              </div>
            </div>

            {protocol !== 'icmp' ? (
              <div className="w-28">
                <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                  目标端口
                </label>
                <input
                  type="number"
                  min={1}
                  max={65535}
                  value={port}
                  onChange={(e) => setPort(Number(e.target.value))}
                  className="af-input mono tnum"
                />
              </div>
            ) : (
              <div className="w-24">
                <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                  最大跳数
                </label>
                <input
                  type="number"
                  min={1}
                  max={30}
                  value={maxHops}
                  onChange={(e) => setMaxHops(Number(e.target.value))}
                  className="af-input mono tnum"
                />
              </div>
            )}

            <div>
              <label className="block text-[12px] font-medium mb-1" style={{ color: 'var(--text-dim)' }}>
                目标 IP / 域名
              </label>
              <input
                value={target}
                onChange={(e) => setTarget(e.target.value)}
                required
                placeholder="例如：1.1.1.1 / 202.97.33.1 / example.com"
                className="af-input mono"
              />
            </div>

            <button
              type="submit"
              disabled={loading || !nodeId || selectedNode?.status !== 1}
              className="af-btn af-btn-lime !h-[38px]"
            >
              <Play className="h-3.5 w-3.5" />
              {loading ? <><Spinner size="sm" /> 追踪中</> : '开始测试'}
            </button>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="text-[11.5px] mr-1" style={{ color: 'var(--text-faint)' }}>
                常用测速节点:
              </span>
              {TRACE_PRESETS.map((p) => (
                <button
                  key={p.target}
                  type="button"
                  disabled={loading || selectedNode?.status !== 1}
                  onClick={() => runTrace(p.target)}
                  className="af-badge slate cursor-pointer hover:opacity-80 transition disabled:opacity-50"
                >
                  {p.label}
                </button>
              ))}
            </div>

            {protocol !== 'icmp' && (
              <div className="flex items-center gap-1.5 text-[11.5px]">
                <span style={{ color: 'var(--text-faint)' }}>常用端口:</span>
                {[80, 443, 8443].map((p) => (
                  <button
                    key={p}
                    type="button"
                    onClick={() => setPort(p)}
                    className={`af-badge mono cursor-pointer ${port === p ? 'ok' : ''}`}
                  >
                    {p}
                  </button>
                ))}
              </div>
            )}
          </div>
        </form>

        {error && <div className="af-alert err">{error}</div>}

        {selectedNode && selectedNode.status !== 1 && (
          <div className="af-alert err">
            当前选中的节点「{selectedNode.name}」处于离线状态，请选择在线节点执行路由测试。
          </div>
        )}

        {/* Recent History Pills */}
        {history.length > 0 && (
          <div className="flex flex-wrap items-center gap-2 text-[11.5px]">
            <span style={{ color: 'var(--text-faint)' }}>本次记录:</span>
            {history.map((h) => (
              <button
                key={h.id}
                type="button"
                onClick={() => setResult(h.result)}
                className={`af-badge mono cursor-pointer ${result === h.result ? 'ok' : ''}`}
              >
                {h.nodeName} → {h.result.target} ({(h.result.protocol || 'icmp').toUpperCase()}
                {h.result.protocol && h.result.protocol !== 'icmp' && h.result.port ? `:${h.result.port}` : ''})
              </button>
            ))}
          </div>
        )}

        {loading && (
          <div className="af-card py-14 text-center text-[13px]" style={{ color: 'var(--text-faint)' }}>
            正在从「{selectedNode?.name}」执行 {(protocol || 'icmp').toUpperCase()}
            {protocol !== 'icmp' ? `:${port}` : ''} 逐跳路由追踪（约 3~20 秒）...
          </div>
        )}

        {result && !loading && (
          <div className="space-y-4">
            {/* Summary Strip */}
            <div className="af-card px-5 py-3 flex flex-wrap items-center justify-between gap-3 text-[12.5px] mono">
              <div className="flex flex-wrap items-center gap-4">
                <span>
                  <span style={{ color: 'var(--text-faint)' }}>目标 </span>
                  <strong className="font-semibold">{result.target}</strong>
                  {result.resolved_ip && result.resolved_ip !== result.target && (
                    <span style={{ color: 'var(--text-dim)' }}> ({result.resolved_ip})</span>
                  )}
                </span>
                <span className="af-badge slate uppercase">
                  {result.protocol || 'icmp'}
                  {result.protocol && result.protocol !== 'icmp' && result.port ? `:${result.port}` : ''}
                </span>
              </div>
              <div className="flex flex-wrap items-center gap-4 tnum" style={{ color: 'var(--text-dim)' }}>
                <span>引擎: {result.method || '-'}</span>
                <span>跳数: {result.hops?.length || 0}</span>
                <span>耗时: {(result.duration_ms / 1000).toFixed(2)}s</span>
              </div>
            </div>

            {result.error && <div className="af-alert err">{result.error}</div>}

            {/* Hops Table */}
            <div className="af-table-wrap">
              <table className="af-table">
                <thead>
                  <tr>
                    <th className="w-16">TTL</th>
                    <th>IP 地址</th>
                    <th className="w-32">延迟</th>
                    <th className="w-24">丢包</th>
                    <th className="w-28">ASN</th>
                    <th>归属地 / 运营商</th>
                  </tr>
                </thead>
                <tbody>
                  {(result.hops || []).map((h) => {
                    const lat = h.latency_ms || 0;
                    const latCls = lat <= 60 ? 'ok' : lat <= 150 ? 'warn' : 'err';
                    return (
                      <tr key={h.ttl} className={h.timeout ? 'rs-off' : 'rs-ok'}>
                        <td className="mono font-semibold tnum">{h.ttl}</td>
                        <td className="mono text-[12.5px]">
                          {h.timeout ? (
                            <span style={{ color: 'var(--text-faint)' }}>* * * (请求超时)</span>
                          ) : (
                            <>
                              <span>{h.ip || '-'}</span>
                              {h.host && h.host !== h.ip && (
                                <span className="ml-2 text-[11px]" style={{ color: 'var(--text-faint)' }}>
                                  {h.host}
                                </span>
                              )}
                            </>
                          )}
                        </td>
                        <td>
                          {h.timeout ? (
                            <span className="mono text-[11.5px]" style={{ color: 'var(--text-faint)' }}>-</span>
                          ) : (
                            <span className={`af-badge ${latCls} mono tnum`}>
                              {lat.toFixed(2)} ms
                            </span>
                          )}
                        </td>
                        <td className="mono text-[12px] tnum" style={{ color: h.loss_pct ? 'var(--warn)' : 'var(--text-faint)' }}>
                          {h.loss_pct ? `${Math.round(h.loss_pct)}%` : '0%'}
                        </td>
                        <td className="mono text-[12px]" style={{ color: 'var(--text-dim)' }}>
                          {h.asn || '-'}
                        </td>
                        <td className="text-[12.5px]" style={{ color: 'var(--text-dim)' }}>
                          {[h.location, h.org].filter(Boolean).join(' · ') || '-'}
                        </td>
                      </tr>
                    );
                  })}
                  {(!result.hops || result.hops.length === 0) && (
                    <tr>
                      <td colSpan={6} className="py-10 text-center" style={{ color: 'var(--text-faint)' }}>
                        未解析到有效路由跳数
                      </td>
                    </tr>
                  )}
                </tbody>
              </table>
            </div>
          </div>
        )}

        {!result && !loading && (
          <div className="af-card py-16 px-6 flex flex-col items-center justify-center text-center">
            <div
              className="w-12 h-12 flex items-center justify-center border mb-3"
              style={{
                borderColor: 'var(--border)',
                background: 'var(--bg-soft)',
                borderRadius: 'var(--radius)',
                color: 'var(--text-faint)',
              }}
            >
              <Route className="h-5 w-5" strokeWidth={1.6} />
            </div>
            <p className="text-[13px]" style={{ color: 'var(--text-faint)' }}>
              选择发起节点、探测协议（ICMP / TCP / UDP）并输入目标 IP 后点击「开始测试」。
            </p>
          </div>
        )}
      </main>
    </>
  );
};
