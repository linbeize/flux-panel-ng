import React, { useEffect, useState } from 'react';
import { RefreshCw } from 'lucide-react';
import { apiFetch, formatBytes, formatSpeed, formatUptime } from '../api';
import { Topbar } from '../components/Topbar';
import { MonitorNodeItem, MonitorResponse } from '../types';
import { ThemeMode } from '../App';

interface Props {
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
}

function buildMiniSpark(history: number[]): string {
  if (!history || history.length < 2) return '0,22 100,22';
  const max = Math.max(1, ...history);
  return history
    .map((v, i) => {
      const x = (i / (history.length - 1)) * 100;
      const y = 22 - Math.round((v / max) * 18);
      return `${x.toFixed(1)},${y}`;
    })
    .join(' ');
}

export const MonitorPage: React.FC<Props> = ({ topbar }) => {
  const [view, setView] = useState<'card' | 'list'>('card');
  const [data, setData] = useState<MonitorResponse | null>(null);
  const [loading, setLoading] = useState(true);

  const load = async () => {
    try {
      const res = await apiFetch<MonitorResponse>('/api/v1/monitor');
      setData(res);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
    const timer = setInterval(load, 5000);
    return () => clearInterval(timer);
  }, []);

  const sum = data?.summary;
  const nodes = data?.nodes || [];

  return (
    <>
      <Topbar
        title="监控"
        subtitle="每 5 秒自动刷新节点 CPU、内存、磁盘、网卡带宽与活跃规则实时速率"
        actions={
          <div className="flex items-center gap-2">
            <div className="af-seg">
              <button onClick={() => setView('card')} className={view === 'card' ? 'active' : ''}>
                卡片
              </button>
              <button onClick={() => setView('list')} className={view === 'list' ? 'active' : ''}>
                列表
              </button>
            </div>
            <button onClick={load} className="af-btn af-btn-outline">
              <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
              刷新
            </button>
          </div>
        }
        {...topbar}
      />

      <main className="flex-1 px-5 md:px-10 py-6 space-y-5 max-w-[1760px] w-full mx-auto">
        {/* Compact Status Strip */}
        <div className="af-card px-5 py-3 flex flex-wrap items-center justify-between gap-4 text-[12.5px] mono tnum">
          <div className="flex flex-wrap items-center gap-5">
            <span className="af-badge ok">
              <span className="af-dot" />
              {sum?.online_nodes ?? 0}/{sum?.total_nodes ?? 0} 在线
            </span>
            <span>
              <span style={{ color: 'var(--text-faint)' }}>网卡 </span>
              ↓ {formatSpeed(sum?.total_nic_rx_bps || 0)} · ↑ {formatSpeed(sum?.total_nic_tx_bps || 0)}
            </span>
            <span>
              <span style={{ color: 'var(--text-faint)' }}>转发 </span>
              ↓ {formatSpeed(sum?.total_fwd_in_bps || 0)} · ↑ {formatSpeed(sum?.total_fwd_out_bps || 0)}
            </span>
          </div>
          <div style={{ color: 'var(--text-dim)' }}>总连接 {sum?.total_conns ?? 0}</div>
        </div>

        {view === 'card' ? (
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-5">
            {nodes.map((n) => (
              <MonitorCard key={n.id} node={n} />
            ))}
          </div>
        ) : (
          <div className="af-table-wrap">
            <table className="af-table">
              <thead>
                <tr>
                  <th>节点</th>
                  <th>状态</th>
                  <th>CPU / 负载</th>
                  <th>内存</th>
                  <th>磁盘</th>
                  <th>网卡速率</th>
                  <th>转发速率</th>
                  <th>连接</th>
                </tr>
              </thead>
              <tbody>
                {nodes.map((n) => {
                  const memPct = n.mem_total_bytes > 0 ? Math.round((n.mem_used_bytes / n.mem_total_bytes) * 100) : 0;
                  const diskPct = n.disk_total_bytes > 0 ? Math.round((n.disk_used_bytes / n.disk_total_bytes) * 100) : 0;
                  return (
                    <tr key={n.id} className={n.status === 1 ? 'rs-ok' : 'rs-off'}>
                      <td>
                        <div className="font-semibold text-[13px]">{n.name}</div>
                        <div className="mono text-[11px]" style={{ color: 'var(--text-faint)' }}>
                          {n.os ? `${n.os}/${n.arch}` : '-'} · {formatUptime(n.uptime_seconds)}
                        </div>
                      </td>
                      <td>
                        <span className={`af-badge ${n.status === 1 ? 'ok' : ''}`}>
                          <span className="af-dot" />
                          {n.status === 1 ? '在线' : '离线'}
                        </span>
                      </td>
                      <td className="mono text-[12px] tnum">
                        {n.cpu_percent.toFixed(1)}% · {n.load1.toFixed(2)}
                      </td>
                      <td className="mono text-[12px] tnum">
                        {memPct}% ({formatBytes(n.mem_used_bytes)})
                      </td>
                      <td className="mono text-[12px] tnum">
                        {diskPct}% ({formatBytes(n.disk_used_bytes)})
                      </td>
                      <td className="mono text-[11.5px] tnum">
                        ↓ {formatSpeed(n.net_rx_bps)} / ↑ {formatSpeed(n.net_tx_bps)}
                      </td>
                      <td className="mono text-[11.5px] tnum">
                        ↓ {formatSpeed(n.fwd_in_bps)} / ↑ {formatSpeed(n.fwd_out_bps)}
                      </td>
                      <td className="mono text-[12px] font-semibold tnum">{n.active_conns}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}

        {!loading && nodes.length === 0 && (
          <div className="af-card py-12 text-center text-[13px]" style={{ color: 'var(--text-faint)' }}>
            暂无节点可监控，前往「节点」添加并接入 `flux-agent`。
          </div>
        )}
      </main>
    </>
  );
};

const MonitorCard: React.FC<{ node: MonitorNodeItem }> = ({ node }) => {
  const memPct = node.mem_total_bytes > 0 ? Math.min(100, Math.round((node.mem_used_bytes / node.mem_total_bytes) * 100)) : 0;
  const diskPct = node.disk_total_bytes > 0 ? Math.min(100, Math.round((node.disk_used_bytes / node.disk_total_bytes) * 100)) : 0;
  const cpuPct = Math.min(100, Math.max(0, Math.round(node.cpu_percent)));
  const spark = buildMiniSpark(node.history || []);

  return (
    <div className="af-card p-5 space-y-4">
      <div className="flex items-start justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <span className={`af-badge ${node.status === 1 ? 'ok' : ''}`}>
              <span className="af-dot" />
              {node.status === 1 ? '在线' : '离线'}
            </span>
            <h3 className="text-[14.5px] font-semibold">{node.name}</h3>
          </div>
          <div className="mono text-[11.5px] mt-1" style={{ color: 'var(--text-faint)' }}>
            {node.os ? `${node.os}/${node.arch}` : '-'} · {node.kernel || 'kernel'} · 运行 {formatUptime(node.uptime_seconds)}
          </div>
        </div>
        <div className="flex items-center gap-1">
          {node.nftables_ready && <span className="af-badge ok">nftables</span>}
          {node.tc_ready && <span className="af-badge ok">tc</span>}
        </div>
      </div>

      {/* 3 Mini Resource Bars (CPU, Memory, Disk) */}
      <div className="grid grid-cols-3 gap-3 text-[11.5px]">
        <div>
          <div className="flex justify-between mb-1 mono tnum">
            <span style={{ color: 'var(--text-faint)' }}>CPU</span>
            <span>{node.cpu_percent.toFixed(1)}%</span>
          </div>
          <div className="af-mini-bar">
            <div className="af-mini-fill" style={{ width: `${cpuPct}%`, background: 'var(--accent)' }} />
          </div>
        </div>
        <div>
          <div className="flex justify-between mb-1 mono tnum">
            <span style={{ color: 'var(--text-faint)' }}>内存</span>
            <span>{memPct}%</span>
          </div>
          <div className="af-mini-bar">
            <div className="af-mini-fill" style={{ width: `${memPct}%`, background: 'var(--c-violet)' }} />
          </div>
        </div>
        <div>
          <div className="flex justify-between mb-1 mono tnum">
            <span style={{ color: 'var(--text-faint)' }}>磁盘</span>
            <span>{diskPct}%</span>
          </div>
          <div className="af-mini-bar">
            <div className="af-mini-fill" style={{ width: `${diskPct}%`, background: 'var(--c-green)' }} />
          </div>
        </div>
      </div>

      {/* Bandwidth Sparkline */}
      <div className="p-2.5 border rounded-[2px]" style={{ background: 'var(--bg-soft)', borderColor: 'var(--border-soft)' }}>
        <div className="flex justify-between text-[11px] mono mb-1" style={{ color: 'var(--text-faint)' }}>
          <span>实时带宽曲线</span>
          <span className="tnum">{formatSpeed(node.net_rx_bps + node.net_tx_bps + node.fwd_in_bps + node.fwd_out_bps)}</span>
        </div>
        <svg viewBox="0 0 100 24" className="w-full h-7" preserveAspectRatio="none">
          <polyline fill="none" stroke="var(--ok)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" points={spark} />
        </svg>
      </div>

      {/* Key-Value Metrics */}
      <div className="grid grid-cols-2 text-[12px] mono tnum">
        <div className="py-1.5 border-t flex justify-between pr-3" style={{ borderColor: 'var(--border-soft)' }}>
          <span style={{ color: 'var(--text-faint)' }}>网卡</span>
          <span>↓{formatSpeed(node.net_rx_bps)} ↑{formatSpeed(node.net_tx_bps)}</span>
        </div>
        <div className="py-1.5 border-t flex justify-between" style={{ borderColor: 'var(--border-soft)' }}>
          <span style={{ color: 'var(--text-faint)' }}>转发</span>
          <span>↓{formatSpeed(node.fwd_in_bps)} ↑{formatSpeed(node.fwd_out_bps)}</span>
        </div>
        <div className="py-1.5 border-t flex justify-between pr-3" style={{ borderColor: 'var(--border-soft)' }}>
          <span style={{ color: 'var(--text-faint)' }}>连接</span>
          <span>{node.active_conns}</span>
        </div>
        <div className="py-1.5 border-t flex justify-between" style={{ borderColor: 'var(--border-soft)' }}>
          <span style={{ color: 'var(--text-faint)' }}>负载</span>
          <span>{node.load1.toFixed(2)}</span>
        </div>
      </div>

      {/* Active Rules Live Traffic */}
      {node.rules && node.rules.length > 0 && (
        <div className="pt-2 border-t space-y-1.5" style={{ borderColor: 'var(--border-soft)' }}>
          <div className="text-[11px] font-semibold" style={{ color: 'var(--text-faint)' }}>
            节点活跃规则 ({node.rules.length})
          </div>
          {node.rules.map((r) => (
            <div key={r.id} className="flex items-center justify-between text-[11.5px] mono tnum">
              <span className="truncate">
                <span className="font-semibold">:{r.in_port}</span> {r.name}
              </span>
              <span style={{ color: 'var(--text-dim)' }}>
                {r.active_conns} 连接 · ↓{formatSpeed(r.in_bps)} ↑{formatSpeed(r.out_bps)}
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
