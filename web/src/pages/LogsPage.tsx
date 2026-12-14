import React, { useEffect, useState } from 'react';
import { Eye, EyeOff } from 'lucide-react';
import { apiFetch } from '../api';
import { Select } from '../components/Select';
import { Topbar } from '../components/Topbar';
import { Spinner, TableSkeleton } from '../components/Loading';
import { AuditLogItem } from '../types';
import { ThemeMode } from '../App';

interface Props {
  topbar: {
    theme: ThemeMode;
    onToggleTheme: () => void;
    onOpenMenu: () => void;
  };
}

function maskIP(ip: string): string {
  if (!ip) return '-';
  const parts = ip.split('.');
  if (parts.length === 4) {
    return `${parts[0]}.${parts[1]}.*.*`;
  }
  return '***';
}

export const LogsPage: React.FC<Props> = ({ topbar }) => {
  const [category, setCategory] = useState<'audit' | 'conn'>('audit');
  const [showIP, setShowIP] = useState(false);
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [action, setAction] = useState('');
  const [ip, setIP] = useState('');
  const [logs, setLogs] = useState<AuditLogItem[]>([]);
  const [loading, setLoading] = useState(false);

  const load = async (cat = category, resetFilters = false) => {
    setLoading(true);
    try {
      const qs = new URLSearchParams();
      qs.set('category', cat);
      if (!resetFilters) {
        if (from) qs.set('from', from);
        if (to) qs.set('to', to);
        if (action) qs.set('action', action);
        if (ip) qs.set('ip', ip);
      }
      const data = await apiFetch<AuditLogItem[]>(`/api/v1/logs?${qs.toString()}`);
      setLogs(data || []);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load(category);
  }, [category]);

  const handleSearch = (e: React.FormEvent) => {
    e.preventDefault();
    load(category);
  };

  return (
    <>
      <Topbar
        title="日志"
        subtitle="账号登录、规则变更审计记录与连通性诊断历史"
        {...topbar}
      />

      <main className="flex-1 px-3.5 sm:px-5 md:px-10 py-5 md:py-6 space-y-4 max-w-[1760px] w-full mx-auto">
        {/* Toolbar: Category & IP Toggle */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="af-seg">
            <button
              onClick={() => setCategory('audit')}
              className={category === 'audit' ? 'active' : ''}
            >
              操作日志
            </button>
            <button
              onClick={() => setCategory('conn')}
              className={category === 'conn' ? 'active' : ''}
            >
              连接日志
            </button>
          </div>
          <button
            onClick={() => setShowIP((v) => !v)}
            aria-label={showIP ? '隐藏 IP' : '显示 IP'}
            className="af-btn af-btn-outline af-btn-sm"
          >
            {showIP ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
            <span>{showIP ? '隐藏 IP' : '显示 IP'}</span>
          </button>
        </div>

        {/* Filter Card */}
        <form onSubmit={handleSearch} className="af-card p-4 grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-[1fr_1fr_1fr_1fr_auto] gap-3 items-end">
          <div>
            <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>从</label>
            <input type="date" value={from} onChange={(e) => setFrom(e.target.value)} className="af-input mono text-[12px]" />
          </div>
          <div>
            <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>到</label>
            <input type="date" value={to} onChange={(e) => setTo(e.target.value)} className="af-input mono text-[12px]" />
          </div>
          <div>
            <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>动作类型</label>
            <Select
              value={action}
              onChange={(v) => setAction(v)}
              className="text-[12.5px]"
              options={[
                { value: '', label: '全部动作' },
                { value: 'auth.login', label: 'auth.login' },
                { value: 'forward.create', label: 'forward.create' },
                { value: 'forward.update', label: 'forward.update' },
                { value: 'forward.toggle', label: 'forward.toggle' },
                { value: 'forward.delete', label: 'forward.delete' },
                { value: 'forward.diagnose', label: 'forward.diagnose' },
                { value: 'node.traceroute', label: 'node.traceroute' },
                { value: 'redeem.use', label: 'redeem.use' },
                { value: 'node.', label: 'node.*' },
                { value: 'tunnel.', label: 'tunnel.*' },
              ]}
            />
          </div>
          <div>
            <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>来源 IP</label>
            <input
              value={ip}
              onChange={(e) => setIP(e.target.value)}
              placeholder="127.0.0.1"
              className="af-input mono text-[12.5px]"
            />
          </div>
          <div className="flex items-center gap-2">
            <button type="submit" disabled={loading} className="af-btn af-btn-lime !h-[38px]">
              {loading ? <><Spinner size="sm" /> 查询中</> : '查询'}
            </button>
            <button
              type="button"
              onClick={() => {
                setFrom('');
                setTo('');
                setAction('');
                setIP('');
                void load(category, true);
              }}
              className="af-btn af-btn-outline !h-[38px]"
            >
              重置
            </button>
          </div>
        </form>

        {/* Dense Log Table */}
        <div className="af-table-wrap">
          <table className="af-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>用户</th>
                <th>动作</th>
                <th>目标</th>
                <th>详情</th>
                <th>来源 IP</th>
              </tr>
            </thead>
            <tbody>
              {logs.map((l) => (
                <tr key={l.id}>
                  <td className="mono text-[11.5px] tnum whitespace-nowrap" style={{ color: 'var(--text-faint)' }}>
                    {new Date(l.created_at).toLocaleString()}
                  </td>
                  <td className="font-medium text-[12.5px]">{l.username}</td>
                  <td>
                    <span className="af-badge slate mono">{l.action}</span>
                  </td>
                  <td className="mono text-[12px]">{l.target || '-'}</td>
                  <td className="text-[12px] max-w-md truncate" style={{ color: 'var(--text-dim)' }}>
                    {l.detail || '-'}
                  </td>
                  <td className="mono text-[12px]" style={{ color: 'var(--text-faint)' }}>
                    {showIP ? l.source_ip || '-' : maskIP(l.source_ip)}
                  </td>
                </tr>
              ))}
              {loading && logs.length === 0 && <TableSkeleton cols={6} />}
              {!loading && logs.length === 0 && (
                <tr>
                  <td colSpan={6} className="py-10 text-center" style={{ color: 'var(--text-faint)' }}>
                    暂无符合条件的日志记录。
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
