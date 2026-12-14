import React, { useEffect, useState } from 'react';
import { apiFetch, formatBytes } from '../api';
import { Topbar } from '../components/Topbar';
import { TrafficStatsResponse } from '../types';
import { ThemeMode } from '../App';

interface Props {
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
}

const RANGES = [
  { id: 'today', label: '今天' },
  { id: 'yesterday', label: '昨天' },
  { id: '7d', label: '7 天' },
  { id: '30d', label: '30 天' },
  { id: 'month', label: '本月' },
  { id: 'last_month', label: '上月' },
];

export const StatsPage: React.FC<Props> = ({ topbar }) => {
  const [range, setRange] = useState('month');
  const [data, setData] = useState<TrafficStatsResponse | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    setLoading(true);
    apiFetch<TrafficStatsResponse>(`/api/v1/stats/traffic?range=${range}`)
      .then((res) => setData(res))
      .finally(() => setLoading(false));
  }, [range]);

  const series = data?.series || [];
  const totalIn = data?.total_in || 0;
  const totalOut = data?.total_out || 0;
  const grand = totalIn + totalOut;
  const maxVal = Math.max(1, ...series.map((p) => p.in_bytes + p.out_bytes));
  const top = data?.top_forwards || [];

  return (
    <>
      <Topbar
        title="流量统计"
        subtitle="多时间维度流量趋势分析与线路用量排名"
        {...topbar}
      />

      <main className="flex-1 px-3.5 sm:px-5 md:px-10 py-5 md:py-6 space-y-5 max-w-[1760px] w-full mx-auto">
        {/* Compact Summary Strip + Range Switcher */}
        <div className="af-card px-4 sm:px-5 py-3.5 flex flex-col lg:flex-row lg:items-center lg:justify-between gap-3">
          <div className="af-seg overflow-x-auto max-w-full">
            {RANGES.map((r) => (
              <button
                key={r.id}
                onClick={() => setRange(r.id)}
                className={range === r.id ? 'active shrink-0' : 'shrink-0'}
              >
                {r.label}
              </button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-[12.5px] mono tnum">
            <span>
              <span style={{ color: 'var(--text-faint)' }}>区间总计 </span>
              <strong className="text-[14.5px]">{formatBytes(grand)}</strong>
            </span>
            <span>
              <span style={{ color: 'var(--text-faint)' }}>下行入站 </span>
              <span style={{ color: 'var(--ok)' }}>{formatBytes(totalIn)}</span>
            </span>
            <span>
              <span style={{ color: 'var(--text-faint)' }}>上行出站 </span>
              <span>{formatBytes(totalOut)}</span>
            </span>
            <span style={{ color: 'var(--text-faint)' }}>
              {loading ? '加载中...' : `${top.length} 条有流量线路`}
            </span>
          </div>
        </div>

        {/* Stacked Vertical Bar Chart */}
        <div className="af-card p-5">
          <div className="flex items-center justify-between mb-4">
            <h2 className="text-[14px] font-semibold">时段流量分布</h2>
            <div className="flex items-center gap-4 text-[11.5px]" style={{ color: 'var(--text-dim)' }}>
              <span className="inline-flex items-center gap-1.5">
                <span className="w-2.5 h-2.5 inline-block rounded-[1px]" style={{ background: 'var(--chart-down)' }} /> 下行
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="w-2.5 h-2.5 inline-block rounded-[1px]" style={{ background: 'var(--chart-up)' }} /> 上行
              </span>
            </div>
          </div>

          <div className="relative h-56 pt-3">
            <div className="absolute inset-x-0 top-3 bottom-6 flex flex-col justify-between pointer-events-none">
              {[0, 1, 2, 3].map((i) => (
                <div key={i} className="w-full border-t border-dashed" style={{ borderColor: 'var(--border-soft)' }} />
              ))}
            </div>

            <div className="relative h-full flex items-end gap-1 pb-6">
              {series.map((pt, i) => {
                const tot = pt.in_bytes + pt.out_bytes;
                const totPct = tot > 0 ? Math.max(4, Math.round((tot / maxVal) * 100)) : 2;
                const inPct = tot > 0 ? Math.round((pt.in_bytes / tot) * 100) : 50;
                return (
                  <div
                    key={pt.bucket || pt.label || i}
                    className="flex-1 h-full flex flex-col justify-end items-center group"
                    title={`${pt.bucket || pt.label}\n入站: ${formatBytes(pt.in_bytes)}\n出站: ${formatBytes(pt.out_bytes)}`}
                  >
                    <div
                      className="w-full flex flex-col justify-end overflow-hidden rounded-t-[1px] group-hover:opacity-85"
                      style={{ height: `${totPct}%` }}
                    >
                      {tot > 0 ? (
                        <>
                          <div style={{ height: `${100 - inPct}%`, background: 'var(--chart-up)' }} />
                          <div style={{ height: `${inPct}%`, background: 'var(--chart-down)' }} />
                        </>
                      ) : (
                        <div className="w-full h-full" style={{ background: 'var(--border-soft)' }} />
                      )}
                    </div>
                    <span className="absolute -bottom-0.5 text-[10px] mono hidden sm:block" style={{ color: 'var(--text-faint)' }}>
                      {series.length <= 14 || i % 3 === 0 ? pt.label : ''}
                    </span>
                  </div>
                );
              })}
            </div>
          </div>
        </div>

        {/* Route Ranking Table with Inline Percentage Bars */}
        <div className="af-table-wrap">
          <div className="px-4 py-3 border-b flex items-center justify-between" style={{ borderColor: 'var(--border)', background: 'var(--bg-soft)' }}>
            <h3 className="text-[13px] font-semibold">线路排名</h3>
            <span className="mono text-[11.5px] tnum" style={{ color: 'var(--text-faint)' }}>
              按区间总流量排序
            </span>
          </div>
          <table className="af-table">
            <thead>
              <tr>
                <th>#</th>
                <th>规则名称</th>
                <th>模式</th>
                <th>入站</th>
                <th>出站</th>
                <th>合计</th>
                <th className="w-48">占比</th>
              </tr>
            </thead>
            <tbody>
              {top.map((item, idx) => {
                const tot = item.in_bytes + item.out_bytes;
                return (
                  <tr key={item.id} className="rs-ok">
                    <td className="mono text-[12px] tnum">{idx + 1}</td>
                    <td className="font-semibold text-[13px]">{item.name}</td>
                    <td>
                      <span className={`af-badge ${item.tunnel_type === 2 ? 'warn' : 'slate'}`}>
                        {item.tunnel_type === 2 ? '隧道' : '直连'}
                      </span>
                    </td>
                    <td className="mono text-[12px] tnum">{formatBytes(item.in_bytes)}</td>
                    <td className="mono text-[12px] tnum">{formatBytes(item.out_bytes)}</td>
                    <td className="mono text-[12.5px] font-semibold tnum">{formatBytes(tot)}</td>
                    <td>
                      <div className="flex items-center gap-2.5">
                        <div className="flex-1 h-[5px] rounded-[1px] overflow-hidden" style={{ background: 'var(--border-soft)' }}>
                          <div
                            className="h-full"
                            style={{
                              width: `${Math.min(100, Math.max(2, item.share_pct))}%`,
                              background: 'var(--ok)',
                            }}
                          />
                        </div>
                        <span className="mono text-[11.5px] tnum w-11 text-right" style={{ color: 'var(--text-dim)' }}>
                          {item.share_pct.toFixed(1)}%
                        </span>
                      </div>
                    </td>
                  </tr>
                );
              })}
              {top.length === 0 && (
                <tr>
                  <td colSpan={7} className="py-10 text-center" style={{ color: 'var(--text-faint)' }}>
                    当前时间范围内暂无流量记录。
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </main>
    </>
  );
};
