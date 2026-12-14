import React, { Suspense, lazy, useEffect, useState } from 'react';
import {
  Activity,
  ArrowRightLeft,
  BarChart3,
  ChevronRight,
  FileText,
  Gauge,
  GitBranch,
  KeyRound,
  LayoutDashboard,
  LogOut,
  Megaphone,
  Palette,
  Route,
  Server,
  Settings,
  Users,
} from 'lucide-react';
import { apiFetch, clearToken, getToken } from './api';
import { ConfirmViewport, ToastViewport, toast } from './components/Feedback';
import { Modal } from './components/Modal';
const pageLoaders = [
  () => import('./pages/AnnouncementsPage'),
  () => import('./pages/DashboardPage'),
  () => import('./pages/ForwardsPage'),
  () => import('./pages/LogsPage'),
  () => import('./pages/MonitorPage'),
  () => import('./pages/NodesPage'),
  () => import('./pages/SpeedLimitsPage'),
  () => import('./pages/StatsPage'),
  () => import('./pages/TraceroutePage'),
  () => import('./pages/TunnelsPage'),
  () => import('./pages/UsersPage'),
];
const AnnouncementsPage = lazy(() => import('./pages/AnnouncementsPage').then((m) => ({ default: m.AnnouncementsPage })));
const DashboardPage = lazy(() => import('./pages/DashboardPage').then((m) => ({ default: m.DashboardPage })));
const ForwardsPage = lazy(() => import('./pages/ForwardsPage').then((m) => ({ default: m.ForwardsPage })));
import { LoginPage } from './pages/LoginPage';
import { PageLoader, Splash } from './components/Loading';
const LogsPage = lazy(() => import('./pages/LogsPage').then((m) => ({ default: m.LogsPage })));
const MonitorPage = lazy(() => import('./pages/MonitorPage').then((m) => ({ default: m.MonitorPage })));
const NodesPage = lazy(() => import('./pages/NodesPage').then((m) => ({ default: m.NodesPage })));
const SpeedLimitsPage = lazy(() => import('./pages/SpeedLimitsPage').then((m) => ({ default: m.SpeedLimitsPage })));
const StatsPage = lazy(() => import('./pages/StatsPage').then((m) => ({ default: m.StatsPage })));
const TraceroutePage = lazy(() => import('./pages/TraceroutePage').then((m) => ({ default: m.TraceroutePage })));
const TunnelsPage = lazy(() => import('./pages/TunnelsPage').then((m) => ({ default: m.TunnelsPage })));
const UsersPage = lazy(() => import('./pages/UsersPage').then((m) => ({ default: m.UsersPage })));
import { User } from './types';

export type TabId =
  | 'dashboard'
  | 'nodes'
  | 'traceroute'
  | 'tunnels'
  | 'forwards'
  | 'stats'
  | 'notices'
  | 'logs'
  | 'monitor'
  | 'users'
  | 'limits';
export type ThemeMode = 'light' | 'dark';
export type SkinMode = 'blue' | 'orange' | 'cyber' | 'graphite';

const SKINS: { id: SkinMode; label: string; dot: string }[] = [
  { id: 'blue', label: '极简蓝', dot: '#2563eb' },
  { id: 'orange', label: '工业橙', dot: '#ea580c' },
  { id: 'cyber', label: '暗夜青', dot: '#22d3ee' },
  { id: 'graphite', label: '经典石墨', dot: '#34433e' },
];

function initialSkin(): SkinMode {
  const saved = localStorage.getItem('flux_skin');
  if (saved === 'blue' || saved === 'orange' || saved === 'cyber' || saved === 'graphite') {
    return saved;
  }
  return 'blue';
}

export const App: React.FC = () => {
  const [user, setUser] = useState<User | null>(null);
  const [checking, setChecking] = useState(true);
  const [tab, setTab] = useState<TabId>('dashboard');
  const [traceNodeId, setTraceNodeId] = useState<number | undefined>(undefined);
  const [mobileMenu, setMobileMenu] = useState(false);

  const [skin, setSkin] = useState<SkinMode>(initialSkin);
  const [theme, setTheme] = useState<ThemeMode>(() => {
    const saved = localStorage.getItem('flux_theme') as ThemeMode | null;
    if (saved === 'light' || saved === 'dark') return saved;
    return initialSkin() === 'cyber' ? 'dark' : 'light';
  });

  const [secOpen, setSecOpen] = useState(false);
  const [oldPwd, setOldPwd] = useState('');
  const [newPwd, setNewPwd] = useState('');
  const [pwdMsg, setPwdMsg] = useState('');

  useEffect(() => {
    if (theme === 'dark') {
      document.documentElement.setAttribute('data-theme', 'dark');
    } else {
      document.documentElement.removeAttribute('data-theme');
    }
    localStorage.setItem('flux_theme', theme);
  }, [theme]);

  useEffect(() => {
    document.documentElement.setAttribute('data-skin', skin);
    localStorage.setItem('flux_skin', skin);
  }, [skin]);

  const selectSkin = (next: SkinMode) => {
    if (next === 'cyber') {
      setTheme('dark');
    } else if (skin === 'cyber') {
      setTheme('light');
    }
    setSkin(next);
  };

  useEffect(() => {
    const token = getToken();
    if (!token) {
      setChecking(false);
      return;
    }
    apiFetch<User>('/api/v1/auth/me')
      .then((u) => setUser(u))
      .catch(() => clearToken())
      .finally(() => setChecking(false));
  }, []);

  // Warm the page chunks once logged in so tab switches never wait on the network.
  useEffect(() => {
    if (!user) return;
    const warm = () => pageLoaders.forEach((load) => void load().catch(() => {}));
    const ric = (window as any).requestIdleCallback as ((cb: () => void) => number) | undefined;
    const handle = ric ? ric(warm) : window.setTimeout(warm, 800);
    return () => {
      if (!ric) window.clearTimeout(handle);
    };
  }, [user]);

  const toggleTheme = () => setTheme((prev) => (prev === 'dark' ? 'light' : 'dark'));

  if (checking) {
    return <Splash />;
  }

  if (!user) {
    return <LoginPage onSuccess={(u) => setUser(u)} theme={theme} onToggleTheme={toggleTheme} />;
  }

  const isAdmin = user.role === 0;

  const mainNav: { id: TabId; label: string; icon: React.ReactNode }[] = [
    { id: 'dashboard', label: '概览', icon: <LayoutDashboard className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
    { id: 'forwards', label: '转发规则', icon: <ArrowRightLeft className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
    { id: 'nodes', label: '节点', icon: <Server className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
    { id: 'traceroute', label: '路由测试', icon: <Route className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
    { id: 'tunnels', label: '隧道', icon: <GitBranch className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
    { id: 'stats', label: '流量统计', icon: <BarChart3 className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
  ];

  const opsNav: { id: TabId; label: string; icon: React.ReactNode }[] = [
    { id: 'notices', label: '公告', icon: <Megaphone className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
    { id: 'logs', label: '日志', icon: <FileText className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
    { id: 'monitor', label: '监控', icon: <Activity className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
  ];

  const adminNav: { id: TabId; label: string; icon: React.ReactNode }[] = [
    { id: 'users', label: '用户与兑换码', icon: <Users className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
    { id: 'limits', label: '限速策略', icon: <Gauge className="h-[17px] w-[17px]" strokeWidth={1.65} /> },
  ];

  const handleLogout = () => {
    clearToken();
    setUser(null);
  };

  const handleChangePassword = async (e: React.FormEvent) => {
    e.preventDefault();
    setPwdMsg('');
    try {
      await apiFetch('/api/v1/auth/password', {
        method: 'PUT',
        body: JSON.stringify({ old_password: oldPwd, new_password: newPwd }),
      });
      setSecOpen(false);
      setOldPwd('');
      setNewPwd('');
      toast('登录密码已更新', 'ok');
    } catch (err: any) {
      setPwdMsg(err.message);
    }
  };

  const selectTab = (id: TabId) => {
    setTab(id);
    setMobileMenu(false);
  };

  const sharedTopbarProps = {
    theme,
    onToggleTheme: toggleTheme,
    onOpenMenu: () => setMobileMenu(true),
  };

  const renderNavGroup = (items: { id: TabId; label: string; icon: React.ReactNode }[]) =>
    items.map((item) => {
      const active = tab === item.id;
      return (
        <button
          key={item.id}
          onClick={() => selectTab(item.id)}
          className={`af-nav-item ${active ? 'active' : ''}`}
        >
          <span className="flex items-center gap-2.5">
            <span className="af-nav-icon">{item.icon}</span>
            <span>{item.label}</span>
          </span>
          {active && <ChevronRight className="h-3.5 w-3.5 opacity-80" />}
        </button>
      );
    });

  return (
    <div className="min-h-screen flex overflow-x-clip" style={{ background: 'var(--body-bg)', color: 'var(--text)' }}>
      {mobileMenu && (
        <div
          className="fixed inset-0 z-30 bg-black/50 md:hidden"
          onClick={() => setMobileMenu(false)}
        />
      )}

      {/* Left Sticky Sidebar */}
      <aside className={`af-sidebar fixed inset-y-0 left-0 z-40 md:sticky md:top-0 h-[100dvh] max-h-[100dvh] md:h-screen md:max-h-none flex flex-col justify-between ${mobileMenu ? 'open' : ''}`}>
        <div className="flex-1 min-h-0 overflow-y-auto">
          <div className="af-sidebar-brand flex items-center gap-3 px-4 py-4">
            <div
              className="w-[36px] h-[36px] shrink-0 flex items-center justify-center"
              style={{ background: 'var(--signal)', color: 'var(--on-signal)', borderRadius: 'var(--radius-sm)' }}
            >
              <svg viewBox="0 0 24 24" className="w-5 h-5" fill="none" stroke="currentColor" strokeWidth="2.3">
                <path d="M13 2L4 14h7l-1 8 10-12h-7l0-8z" />
              </svg>
            </div>
            <div className="min-w-0">
              <div className="text-[17px] font-bold tracking-tight leading-tight">Flux Panel</div>
              <div className="text-[10px] uppercase tracking-[0.12em] opacity-60 mt-0.5">内核转发控制台</div>
            </div>
          </div>

          <nav className="p-2.5 space-y-1">{renderNavGroup(mainNav)}</nav>
          <nav className="af-sidebar-divider p-2.5 space-y-1">{renderNavGroup(opsNav)}</nav>
          {isAdmin && (
            <nav className="af-sidebar-divider p-2.5 space-y-1">{renderNavGroup(adminNav)}</nav>
          )}
        </div>

        {/* Sidebar Footer: User & Settings */}
        <div className="af-sidebar-divider p-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] shrink-0">
          <div className="flex items-center justify-between gap-2 px-0.5">
            <div className="flex items-center gap-2.5 min-w-0">
              <div
                className="w-7 h-7 shrink-0 flex items-center justify-center mono text-xs font-bold uppercase"
                style={{
                  borderRadius: 'var(--radius-sm)',
                  background: 'var(--signal)',
                  color: 'var(--on-signal)',
                }}
              >
                {user.username.slice(0, 1)}
              </div>
              <div className="min-w-0">
                <div className="text-[12.5px] font-semibold truncate leading-tight">{user.username}</div>
                <div className="text-[10.5px] opacity-65 leading-tight mt-0.5">
                  {isAdmin ? '管理员' : '普通用户'}
                </div>
              </div>
            </div>

            <div className="flex items-center gap-0.5 shrink-0">
              <button
                onClick={() => {
                  setMobileMenu(false);
                  setSecOpen(true);
                }}
                title="用户设置"
                className="w-7 h-7 flex items-center justify-center rounded-[4px] opacity-75 hover:opacity-100 hover:bg-black/10 transition cursor-pointer"
              >
                <Settings className="h-3.5 w-3.5" />
              </button>
              <button
                onClick={handleLogout}
                title="退出登录"
                className="w-7 h-7 flex items-center justify-center rounded-[4px] opacity-75 hover:opacity-100 hover:bg-black/10 transition cursor-pointer"
              >
                <LogOut className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
        </div>
      </aside>

      {/* Fluid Main Column */}
      <div key={tab} className="flex-1 min-w-0 flex flex-col af-page-enter">
        <Suspense fallback={<PageLoader />}>
        {tab === 'dashboard' && <DashboardPage topbar={sharedTopbarProps} onNavigate={selectTab} />}
        {tab === 'nodes' && (
          <NodesPage
            isAdmin={isAdmin}
            topbar={sharedTopbarProps}
            onOpenTraceroute={(id) => {
              setTraceNodeId(id);
              selectTab('traceroute');
            }}
          />
        )}
        {tab === 'traceroute' && <TraceroutePage initialNodeId={traceNodeId} topbar={sharedTopbarProps} />}
        {tab === 'tunnels' && <TunnelsPage isAdmin={isAdmin} topbar={sharedTopbarProps} />}
        {tab === 'forwards' && <ForwardsPage topbar={sharedTopbarProps} />}
        {tab === 'stats' && <StatsPage topbar={sharedTopbarProps} />}
        {tab === 'notices' && <AnnouncementsPage isAdmin={isAdmin} topbar={sharedTopbarProps} />}
        {tab === 'logs' && <LogsPage topbar={sharedTopbarProps} />}
        {tab === 'monitor' && <MonitorPage topbar={sharedTopbarProps} />}
        {tab === 'users' && isAdmin && <UsersPage topbar={sharedTopbarProps} />}
        {tab === 'limits' && isAdmin && <SpeedLimitsPage topbar={sharedTopbarProps} />}
        </Suspense>
      </div>

      {/* User Settings Modal */}
      <Modal open={secOpen} title="用户设置" onClose={() => setSecOpen(false)}>
        <div className="space-y-4">
          <div className="af-card p-4 space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-3">
                <div
                  className="w-9 h-9 flex items-center justify-center border rounded-[2px]"
                  style={{ borderColor: 'var(--border)', background: 'var(--bg-soft)' }}
                >
                  <Palette className="h-4 w-4" style={{ color: 'var(--text-dim)' }} />
                </div>
                <div>
                  <div className="text-[13px] font-semibold">界面风格</div>
                  <div className="text-[11.5px]" style={{ color: 'var(--text-faint)' }}>
                    选择控制面板主题配色与亮暗模式
                  </div>
                </div>
              </div>
              <button
                type="button"
                onClick={toggleTheme}
                className="af-btn af-btn-outline af-btn-sm"
              >
                {theme === 'dark' ? '切换浅色' : '切换深色'}
              </button>
            </div>

            <div className="grid grid-cols-2 gap-2 pt-3 border-t" style={{ borderColor: 'var(--border-soft)' }}>
              {SKINS.map((s) => {
                const active = skin === s.id;
                return (
                  <button
                    key={s.id}
                    type="button"
                    onClick={() => selectSkin(s.id)}
                    className="flex items-center gap-2 px-3 py-2 text-[12px] font-medium cursor-pointer transition border text-left"
                    style={{
                      borderRadius: 'var(--radius-sm)',
                      borderColor: active ? 'var(--signal)' : 'var(--border)',
                      background: active ? 'var(--bg-soft)' : 'transparent',
                      color: 'var(--text)',
                      fontWeight: active ? 640 : 500,
                    }}
                  >
                    <span
                      className="w-2.5 h-2.5 rounded-full shrink-0"
                      style={{ background: s.dot }}
                    />
                    <span className="truncate">{s.label}</span>
                  </button>
                );
              })}
            </div>
          </div>

          <div className="af-card p-4">
            <div className="flex items-center justify-between mb-3">
              <div className="flex items-center gap-3">
                <div
                  className="w-9 h-9 flex items-center justify-center border rounded-[2px]"
                  style={{ borderColor: 'var(--border)', background: 'var(--bg-soft)' }}
                >
                  <KeyRound className="h-4 w-4" style={{ color: 'var(--text-dim)' }} />
                </div>
                <div>
                  <div className="text-[13px] font-semibold">登录密码</div>
                  <div className="text-[11.5px]" style={{ color: 'var(--text-faint)' }}>
                    建议定期修改默认管理员密码
                  </div>
                </div>
              </div>
              <span className="af-badge ok">
                <span className="af-dot" /> 已设
              </span>
            </div>

            <form onSubmit={handleChangePassword} className="space-y-3 pt-3 border-t" style={{ borderColor: 'var(--border-soft)' }}>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>
                    当前密码
                  </label>
                  <input
                    type="password"
                    value={oldPwd}
                    onChange={(e) => setOldPwd(e.target.value)}
                    placeholder="请输入当前密码"
                    required
                    className="af-input"
                  />
                </div>
                <div>
                  <label className="block text-[11.5px] mb-1" style={{ color: 'var(--text-dim)' }}>
                    新密码（至少 6 位）
                  </label>
                  <input
                    type="password"
                    value={newPwd}
                    onChange={(e) => setNewPwd(e.target.value)}
                    placeholder="至少 6 位新密码"
                    required
                    minLength={6}
                    className="af-input"
                  />
                </div>
              </div>
              {pwdMsg && <div className="af-alert err">{pwdMsg}</div>}
              <div className="flex justify-end gap-2">
                <button type="button" onClick={() => setSecOpen(false)} className="af-btn af-btn-outline af-btn-sm">
                  取消
                </button>
                <button type="submit" className="af-btn af-btn-lime af-btn-sm">
                  保存密码
                </button>
              </div>
            </form>
          </div>
        </div>
      </Modal>
      <ToastViewport />
      <ConfirmViewport />
    </div>
  );
};
