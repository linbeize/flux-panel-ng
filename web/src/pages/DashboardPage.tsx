import React, { useEffect, useState } from 'react';
import { Activity, ArrowRight, Calendar, Gauge, RefreshCw, Ticket } from 'lucide-react';
import { apiFetch, formatBytes, formatSpeed } from '../api';
import { Topbar } from '../components/Topbar';
import { DashboardStats } from '../types';
import { TabId, ThemeMode } from '../App';

interface Props {
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
  onNavigate: (tab: TabId) => void;
}

function splitBytes(bytes: number): { num: string; unit: string } {
  if (!bytes || bytes <= 0) return { num: '0', unit: 'B' };
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let idx = 0;
  let val = bytes;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx++;
  }
  return { num: val.toFixed(idx === 0 ? 0 : 2), unit: units[idx] };
}

function buildSparkline(values: number[]): string {
  if (values.length < 2) return '0,13 100,13';
  const max = Math.max(1, ...values);
  return values
    .map((v, i) => {
      const x = (i / (values.length - 1)) * 100;
      const y = 14 - Math.round((v / max) * 12);
      return `${x.toFixed(1)},${y}`;
    })
    .join(' ');
}

const DONUT_COLORS = ['var(--c-cyan)', 'var(--c-yellow)', 'var(--c-green)', 'var(--c-orange)', 'var(--c-violet)'];

export const DashboardPage: React.FC<Props> = ({ topbar, onNavigate }) => {
  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [loading, setLoading] = useState(true);
  const [redeemCode, setRedeemCode] = useState('');
  const [redeeming, setRedeeming] = useState(false);
  const [redeemMsg, setRedeemMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const load = async () => {
    setLoading(true);
    try {
      const d = await apiFetch<DashboardStats>('/api/v1/dashboard');
      setStats(d);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
    const timer = setInterval(load, 8000);
    return () => clearInterval(timer);
  }, []);

  const handleRedeem = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!redeemCode.trim()) return;
    setRedeeming(true);
    setRedeemMsg(null);
    try {
      const res = await apiFetch<{ code: { name: string; flow_gb: number; days: number } }>('/api/v1/redeem', {
        method: 'POST',
        body: JSON.stringify({ code: redeemCode.trim() }),
      });
      setRedeemMsg({
        ok: true,
        text: `兑换成功：${res.code.name} (+${res.code.flow_gb}GB${res.code.days > 0 ? ` / +${res.code.days}天` : ''})`,
      });
      setRedeemCode('');
      await load();
    } catch (err: any) {
      setRedeemMsg({ ok: false, text: err.message || '兑换失败' });
    } finally {
      setRedeeming(false);
    }
  };

  const todayIn = stats?.today_in_bytes || 0;
  const todayOut = stats?.today_out_bytes || 0;
  const todayTotal = todayIn + todayOut;
  const todayParts = splitBytes(todayTotal);

  const monthIn = stats?.month_in_bytes || 0;
  const monthOut = stats?.month_out_bytes || 0;
  const monthTotal = monthIn + monthOut;
  const monthParts = splitBytes(monthTotal);
  const monthInPct = monthTotal > 0 ? Math.round((monthIn / monthTotal) * 100) : 50;
  const monthOutPct = monthTotal > 0 ? 100 - monthInPct : 50;

  const liveIn = stats?.live_in_bps || 0;
  const liveOut = stats?.live_out_bps || 0;
  const liveParts = splitBytes(liveIn + liveOut);

  const userUsed = (stats?.user_in_flow || 0) + (stats?.user_out_flow || 0);
  const userLimit = stats?.user_flow_limit || 0;
  const quotaPct = userLimit > 0 ? Math.min(100, Math.round((userUsed / userLimit) * 100)) : 0;

  const hourSpark = buildSparkline((stats?.traffic_series || []).slice(-12).map((p) => p.in_bytes + p.out_bytes));
  const dailySeries = stats?.daily_series || [];
  const monthSpark = buildSparkline(dailySeries.slice(-14).map((p) => p.in_bytes + p.out_bytes));
  const maxDaily = Math.max(1, ...dailySeries.map((p) => p.in_bytes + p.out_bytes));

  const trendPoints =
    dailySeries.length > 1
      ? dailySeries
          .map((p, i) => {
            const x = ((i + 0.5) / dailySeries.length) * 100;
            const y = 100 - Math.round(((p.in_bytes + p.out_bytes) / maxDaily) * 84) - 5;
            return `${x.toFixed(2)},${y.toFixed(2)}`;
          })
          .join(' ')
      : '';

  const topRoutes = stats?.top_forwards || [];
  const topSum = Math.max(1, topRoutes.reduce((acc, r) => acc + r.in_bytes + r.out_bytes, 0));

  const todayDayLabel = new Date().toISOString().slice(8, 10);

  return (
    <>
      <Topbar
        title="数据概览"
        subtitle="实时节点状态、今日与本月流量统计及配额管理"
        actions={
          <button onClick={load} className="af-btn af-btn-outline">
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
            刷新
          </button>
        }
        {...topbar}
      />

      <main className="flex-1 px-5 md:px-10 py-6 space-y-5 max-w-[1760px] w-full mx-auto">
        {/* Top Plan / Redeem Code Strip */}
        <div className="af-card px-4 py-3 flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <div
              className="w-9 h-9 flex items-center justify-center border rounded-[2px]"
              style={{ borderColor: 'var(--border)', background: 'var(--bg-soft)' }}
            >
              <Ticket className="h-4 w-4" style={{ color: 'var(--text-dim)' }} />
            </div>
            <div>
              <div className="text-[13px] font-semibold">
                {userLimit > 0
                  ? `配额套餐 · 总量 ${formatBytes(userLimit)} · 最大 ${stats?.user_max_forwards ?? 20} 条规则`
                  : '当前套餐 · 不限流量配额'}
              </div>
              <div className="text-[11.5px]" style={{ color: 'var(--text-faint)' }}>
                {stats?.user_exp_time
                  ? `有效期至 ${new Date(stats.user_exp_time).toLocaleDateString()}`
                  : '永久有效 · 支持通过兑换码叠加流量与有效期'}
              </div>
            </div>
          </div>

          <form onSubmit={handleRedeem} className="flex items-center gap-2 w-full sm:w-auto">
            <input
              value={redeemCode}
              onChange={(e) => setRedeemCode(e.target.value)}
              placeholder="输入兑换码"
              className="af-input !h-[32px] flex-1 sm:w-44 mono uppercase text-[12px]"
            />
            <button type="submit" disabled={redeeming} className="af-btn af-btn-lime af-btn-sm shrink-0">
              {redeeming ? '兑换中...' : '兑换'}
            </button>
          </form>
        </div>

        {redeemMsg && (
          <div className={`af-alert ${redeemMsg.ok ? '' : 'err'}`}>{redeemMsg.text}</div>
        )}

        {/* 4-Column Unified KPI Strip */}
        <div className="af-kpis">
          {/* Card 1: 今日流量 (Lead accent card) */}
          <div className="af-kpi-cell af-kpi-lead">
            <div className="flex items-center justify-between">
              <span className="text-[12px] font-medium opacity-75">今日流量</span>
              <span
                className="w-7 h-7 flex items-center justify-center rounded-[var(--radius-sm)]"
                style={{ background: 'rgba(255,255,255,0.10)', color: 'var(--kpi-lead-accent)' }}
              >
                <Activity className="h-3.5 w-3.5" />
              </span>
            </div>
            <div className="mt-3">
              <div className="flex items-baseline gap-1.5 tnum">
                <span style={{ fontSize: 'clamp(28px, 2.5vw, 40px)', fontWeight: 700, letterSpacing: '-0.04em', lineHeight: 1 }}>
                  {todayParts.num}
                </span>
                <span className="mono text-[12px] opacity-75">{todayParts.unit}</span>
              </div>
              <div className="mt-2.5 flex items-center justify-between gap-2">
                <span className="mono text-[11px] opacity-75 tnum">
                  ↓ {formatBytes(todayIn)} · ↑ {formatBytes(todayOut)}
                </span>
                <svg viewBox="0 0 100 16" className="w-16 h-4 shrink-0" preserveAspectRatio="none">
                  <polyline fill="none" stroke="var(--kpi-lead-accent)" strokeWidth="1.6" points={hourSpark} />
                </svg>
              </div>
            </div>
          </div>

          {/* Card 2: 本月累计 */}
          <div className="af-kpi-cell" style={{ '--kpi-line': 'var(--c-yellow)' } as React.CSSProperties}>
            <div className="flex items-center justify-between">
              <span className="text-[12px] font-medium" style={{ color: 'var(--text-dim)' }}>
                本月累计
              </span>
              <Calendar className="h-4 w-4" style={{ color: 'var(--text-dim)' }} />
            </div>
            <div className="mt-3">
              <div className="flex items-baseline gap-1.5 tnum">
                <span style={{ fontSize: 'clamp(26px, 2.3vw, 36px)', fontWeight: 700, letterSpacing: '-0.04em', lineHeight: 1 }}>
                  {monthParts.num}
                </span>
                <span className="mono text-[12px]" style={{ color: 'var(--text-faint)' }}>
                  {monthParts.unit}
                </span>
              </div>
              <div className="mt-2.5 flex items-center justify-between gap-2">
                <span className="mono text-[11px] tnum" style={{ color: 'var(--text-faint)' }}>
                  在线节点 {stats?.online_nodes ?? 0}/{stats?.total_nodes ?? 0}
                </span>
                <svg viewBox="0 0 100 16" className="w-16 h-4 shrink-0" preserveAspectRatio="none">
                  <polyline fill="none" stroke="var(--ok)" strokeWidth="1.5" points={monthSpark} />
                </svg>
              </div>
            </div>
          </div>

          {/* Card 3: 实时总速率 */}
          <div className="af-kpi-cell" style={{ '--kpi-line': 'var(--c-green)' } as React.CSSProperties}>
            <div className="flex items-center justify-between">
              <span className="text-[12px] font-medium" style={{ color: 'var(--text-dim)' }}>
                实时总速率
              </span>
              <Gauge className="h-4 w-4" style={{ color: 'var(--c-green)' }} />
            </div>
            <div className="mt-3">
              <div className="flex items-baseline gap-1.5 tnum">
                <span style={{ fontSize: 'clamp(26px, 2.3vw, 36px)', fontWeight: 700, letterSpacing: '-0.04em', lineHeight: 1 }}>
                  {liveParts.num}
                </span>
                <span className="mono text-[12px]" style={{ color: 'var(--text-faint)' }}>
                  {liveParts.unit}/s
                </span>
              </div>
              <div className="mt-2.5 flex items-center gap-3 mono text-[11px] tnum">
                <span style={{ color: 'var(--ok)' }}>↓ {formatSpeed(liveIn)}</span>
                <span style={{ color: 'var(--text-faint)' }}>↑ {formatSpeed(liveOut)}</span>
              </div>
            </div>
          </div>

          {/* Card 4: 我的配额 */}
          <div className="af-kpi-cell" style={{ '--kpi-line': 'var(--c-orange)' } as React.CSSProperties}>
            <div className="flex items-center justify-between">
              <span className="text-[12px] font-medium" style={{ color: 'var(--text-dim)' }}>
                我的配额
              </span>
              <svg viewBox="0 0 36 36" className="w-[30px] h-[30px] -rotate-90">
                <circle cx="18" cy="18" r="14" fill="none" stroke="var(--border-soft)" strokeWidth="3.5" />
                <circle
                  cx="18"
                  cy="18"
                  r="14"
                  fill="none"
                  stroke="var(--ok)"
                  strokeWidth="3.5"
                  strokeDasharray={`${(quotaPct / 100) * 87.96} 87.96`}
                />
              </svg>
            </div>
            <div className="mt-3">
              <div className="flex items-baseline gap-1.5 tnum">
                <span style={{ fontSize: 'clamp(24px, 2.1vw, 32px)', fontWeight: 700, letterSpacing: '-0.04em', lineHeight: 1 }}>
                  {userLimit > 0 ? `${quotaPct}%` : '∞'}
                </span>
                <span className="mono text-[12px]" style={{ color: 'var(--text-faint)' }}>
                  {userLimit > 0 ? `/ ${formatBytes(userLimit)}` : '无限制'}
                </span>
              </div>
              <div className="mt-2.5 text-[11px] mono tnum" style={{ color: 'var(--text-faint)' }}>
                已用 {formatBytes(userUsed)} · 活跃 {stats?.active_forwards ?? 0}/{stats?.total_forwards ?? 0}
              </div>
            </div>
          </div>
        </div>

        {/* Row 2: Monthly Daily Chart + Summary */}
        <div className="grid grid-cols-1 xl:grid-cols-[1.45fr_1fr] gap-5">
          <div className="af-card p-5">
            <div className="flex items-center justify-between mb-4">
              <div>
                <h2 className="text-[14px] font-semibold">本月每日流量</h2>
                <p className="text-[11.5px]" style={{ color: 'var(--text-faint)' }}>
                  按日聚合入站、出站与合计趋势
                </p>
              </div>
              <button
                onClick={() => onNavigate('stats')}
                className="inline-flex items-center gap-1 text-[12px] font-medium cursor-pointer hover:underline"
                style={{ color: 'var(--text-dim)' }}
              >
                详细报表 <ArrowRight className="h-3.5 w-3.5" />
              </button>
            </div>

            <div className="relative h-52 pt-3">
              <div className="absolute inset-x-0 top-3 bottom-6 flex flex-col justify-between pointer-events-none">
                {[0, 1, 2, 3].map((i) => (
                  <div key={i} className="w-full border-t border-dashed" style={{ borderColor: 'var(--border-soft)' }} />
                ))}
              </div>

              {trendPoints && (
                <svg
                  viewBox="0 0 100 100"
                  preserveAspectRatio="none"
                  className="absolute inset-x-0 top-3 bottom-6 w-full h-[calc(100%-36px)] pointer-events-none z-10"
                >
                  <polyline
                    fill="none"
                    stroke="var(--chart-trend)"
                    strokeWidth="1.4"
                    vectorEffect="non-scaling-stroke"
                    points={trendPoints}
                  />
                </svg>
              )}

              <div className="relative z-0 h-full flex items-end gap-1 pb-6">
                {dailySeries.map((pt, idx) => {
                  const total = pt.in_bytes + pt.out_bytes;
                  const totalPct = total > 0 ? Math.max(4, Math.round((total / maxDaily) * 100)) : 2;
                  const ptInPct = total > 0 ? Math.round((pt.in_bytes / total) * 100) : 50;
                  const isToday = pt.label === todayDayLabel;
                  return (
                    <div
                      key={pt.bucket || pt.label}
                      className="flex-1 h-full flex flex-col justify-end items-center group px-[1px] rounded-[2px]"
                      style={isToday ? { background: 'var(--accent-softer)' } : undefined}
                      title={`${pt.bucket}\n入站: ${formatBytes(pt.in_bytes)}\n出站: ${formatBytes(pt.out_bytes)}`}
                    >
                      <div
                        className="w-full flex flex-col justify-end overflow-hidden rounded-t-[1px] transition-opacity group-hover:opacity-85"
                        style={{ height: `${totalPct}%` }}
                      >
                        {total > 0 ? (
                          <>
                            <div style={{ height: `${100 - ptInPct}%`, background: 'var(--chart-up)' }} />
                            <div style={{ height: `${ptInPct}%`, background: 'var(--chart-down)' }} />
                          </>
                        ) : (
                          <div className="w-full h-full" style={{ background: 'var(--border-soft)' }} />
                        )}
                      </div>
                      <span
                        className="absolute -bottom-0.5 text-[10px] mono hidden sm:block"
                        style={{ color: 'var(--text-faint)' }}
                      >
                        {idx % 4 === 0 || isToday ? pt.label : ''}
                      </span>
                    </div>
                  );
                })}
              </div>
            </div>

            <div className="mt-3 pt-3 border-t flex items-center gap-5 text-[11.5px]" style={{ borderColor: 'var(--border-soft)', color: 'var(--text-dim)' }}>
              <span className="inline-flex items-center gap-1.5">
                <span className="w-2.5 h-2.5 inline-block rounded-[1px]" style={{ background: 'var(--chart-down)' }} /> 下行 / 入站
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="w-2.5 h-2.5 inline-block rounded-[1px]" style={{ background: 'var(--chart-up)' }} /> 上行 / 出站
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="w-3.5 h-0.5 inline-block" style={{ background: 'var(--chart-trend)' }} /> 合计趋势
              </span>
            </div>
          </div>

          <div className="af-card p-5 flex flex-col justify-between">
            <div>
              <h2 className="text-[14px] font-semibold">本月汇总</h2>
              <div className="mt-3 flex items-baseline gap-2 tnum">
                <span className="text-[32px] font-bold tracking-tight leading-none">{monthParts.num}</span>
                <span className="mono text-[13px]" style={{ color: 'var(--text-faint)' }}>{monthParts.unit}</span>
              </div>

              <div className="mt-4">
                <div className="h-[4px] w-full flex overflow-hidden rounded-[1px]" style={{ background: 'var(--border-soft)' }}>
                  <div style={{ width: `${monthInPct}%`, background: 'var(--chart-down)' }} />
                  <div style={{ width: `${monthOutPct}%`, background: 'var(--chart-up)' }} />
                </div>
                <div className="mt-1.5 flex justify-between text-[11px] mono tnum" style={{ color: 'var(--text-faint)' }}>
                  <span>下行 {monthInPct}%</span>
                  <span>上行 {monthOutPct}%</span>
                </div>
              </div>
            </div>

            <div className="mt-5 grid grid-cols-2 text-[12.5px]">
              <KVCell label="本月入站" value={formatBytes(monthIn)} />
              <KVCell label="本月出站" value={formatBytes(monthOut)} />
              <KVCell label="今日流量" value={formatBytes(todayTotal)} />
              <KVCell label="实时总速率" value={formatSpeed(liveIn + liveOut)} />
              <KVCell label="在线节点" value={`${stats?.online_nodes ?? 0} / ${stats?.total_nodes ?? 0}`} />
              <KVCell label="活跃规则" value={`${stats?.active_forwards ?? 0} / ${stats?.total_forwards ?? 0}`} />
            </div>
          </div>
        </div>

        {/* Row 3: Quota Gauge + Top Routes Donut */}
        <div className="grid grid-cols-1 xl:grid-cols-2 gap-5">
          <div className="af-card p-5">
            <h2 className="text-[14px] font-semibold mb-4">我的流量配额</h2>
            <div className="flex items-center gap-5">
              <div className="relative w-24 h-24 shrink-0 flex items-center justify-center">
                <svg viewBox="0 0 100 100" className="w-full h-full -rotate-90">
                  <circle cx="50" cy="50" r="40" fill="none" stroke="var(--border-soft)" strokeWidth="8" />
                  <circle
                    cx="50"
                    cy="50"
                    r="40"
                    fill="none"
                    stroke="var(--ok)"
                    strokeWidth="8"
                    strokeDasharray={`${(quotaPct / 100) * 251.3} 251.3`}
                  />
                </svg>
                <div className="absolute inset-0 flex flex-col items-center justify-center tnum">
                  <span className="text-[18px] font-bold leading-none">{userLimit > 0 ? `${quotaPct}%` : '∞'}</span>
                  <span className="text-[10px] mt-1" style={{ color: 'var(--text-faint)' }}>周期已用</span>
                </div>
              </div>

              <div className="flex-1 min-w-0 space-y-2.5">
                <div className="flex items-baseline justify-between gap-2">
                  <span className="text-[15px] font-semibold mono tnum">
                    {formatBytes(userUsed)} / {userLimit > 0 ? formatBytes(userLimit) : '不限'}
                  </span>
                  <span className="text-[11.5px]" style={{ color: 'var(--text-faint)' }}>
                    {userLimit > 0 ? (userLimit > userUsed ? `剩余 ${formatBytes(userLimit - userUsed)}` : '已用尽') : '不限配额'}
                  </span>
                </div>
                <div className="af-bar-seg">
                  <div className="af-bar-seg-fill" style={{ width: `${userLimit > 0 ? quotaPct : 0}%` }} />
                </div>
                <div className="flex justify-between text-[11.5px] mono tnum" style={{ color: 'var(--text-faint)' }}>
                  <span>入站 {formatBytes(stats?.user_in_flow || 0)}</span>
                  <span>出站 {formatBytes(stats?.user_out_flow || 0)}</span>
                </div>
              </div>
            </div>
          </div>

          <div className="af-card p-5">
            <div className="flex items-center justify-between mb-3">
              <h2 className="text-[14px] font-semibold">本月线路 Top</h2>
              <button
                onClick={() => onNavigate('stats')}
                className="inline-flex items-center gap-1 text-[12px] font-medium cursor-pointer hover:underline"
                style={{ color: 'var(--text-dim)' }}
              >
                全部分析 <ArrowRight className="h-3.5 w-3.5" />
              </button>
            </div>

            {topRoutes.length > 0 ? (
              <div className="flex flex-col sm:flex-row items-center gap-5">
                {/* Donut Chart */}
                <div className="relative w-24 h-24 shrink-0">
                  <svg viewBox="0 0 100 100" className="w-full h-full -rotate-90">
                    {(() => {
                      let offset = 0;
                      const C = 2 * Math.PI * 38;
                      return topRoutes.map((r, i) => {
                        const val = r.in_bytes + r.out_bytes;
                        const len = (val / topSum) * C;
                        const el = (
                          <circle
                            key={r.id}
                            cx="50"
                            cy="50"
                            r="38"
                            fill="none"
                            stroke={DONUT_COLORS[i % DONUT_COLORS.length]}
                            strokeWidth="12"
                            strokeDasharray={`${len} ${C}`}
                            strokeDashoffset={-offset}
                          />
                        );
                        offset += len;
                        return el;
                      });
                    })()}
                  </svg>
                  <div className="absolute inset-0 flex flex-col items-center justify-center text-center">
                    <span className="text-[11px] font-bold mono tnum">{formatBytes(monthTotal)}</span>
                    <span className="text-[9.5px]" style={{ color: 'var(--text-faint)' }}>本月总量</span>
                  </div>
                </div>

                {/* Ranked Routes */}
                <div className="flex-1 w-full space-y-2">
                  {topRoutes.map((r, idx) => {
                    const tot = r.in_bytes + r.out_bytes;
                    const pct = Math.max(4, Math.round((tot / topSum) * 100));
                    return (
                      <div key={r.id} className="space-y-1">
                        <div className="flex items-center justify-between text-[12px] gap-2">
                          <div className="flex items-center gap-2 min-w-0">
                            <span
                              className="w-4 h-4 shrink-0 flex items-center justify-center mono text-[10px] font-bold rounded-[1px]"
                              style={{ background: 'var(--panel-2)', color: 'var(--text-dim)' }}
                            >
                              {idx + 1}
                            </span>
                            <span className="font-medium truncate">{r.name}</span>
                            <span className="af-badge slate !py-0 !text-[10px]">
                              {r.tunnel_type === 2 ? 'TLS' : '直连'}
                            </span>
                          </div>
                          <span className="mono text-[11.5px] tnum shrink-0" style={{ color: 'var(--text-dim)' }}>
                            {formatBytes(tot)}
                          </span>
                        </div>
                        <div className="h-[3px] w-full rounded-[1px]" style={{ background: 'var(--border-soft)' }}>
                          <div
                            className="h-full rounded-[1px]"
                            style={{ width: `${pct}%`, background: DONUT_COLORS[idx % DONUT_COLORS.length] }}
                          />
                        </div>
                      </div>
                    );
                  })}
                </div>
              </div>
            ) : (
              <div className="py-6 text-center text-[12.5px]" style={{ color: 'var(--text-faint)' }}>
                本月暂无转发流量记录，产生流量后将自动展示线路排行。
              </div>
            )}
          </div>
        </div>
      </main>
    </>
  );
};

const KVCell: React.FC<{ label: string; value: string }> = ({ label, value }) => (
  <div className="py-2.5 pr-3 border-t flex items-center justify-between gap-2" style={{ borderColor: 'var(--border-soft)' }}>
    <span style={{ color: 'var(--text-faint)' }}>{label}</span>
    <span className="mono font-medium tnum">{value}</span>
  </div>
);
