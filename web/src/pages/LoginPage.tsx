import React, { useState } from 'react';
import { Moon, Sun } from 'lucide-react';
import { apiFetch, setToken } from '../api';
import { User } from '../types';
import { Spinner } from '../components/Loading';

interface Props {
  onSuccess: (user: User) => void;
  theme: 'light' | 'dark';
  onToggleTheme: () => void;
}

export const LoginPage: React.FC<Props> = ({ onSuccess, theme, onToggleTheme }) => {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');
    setLoading(true);
    try {
      const res = await apiFetch<{ token: string; user: User }>('/api/v1/auth/login', {
        method: 'POST',
        body: JSON.stringify({ username, password }),
      });
      setToken(res.token);
      onSuccess(res.user);
    } catch (err: any) {
      setError(err.message || '登录失败');
    } finally {
      setLoading(false);
    }
  };

  return (
    <div
      className="min-h-[100dvh] flex items-center justify-center px-4 py-8 md:p-6"
      style={{ background: 'var(--body-bg)' }}
    >
      <div
        className="w-full max-w-[420px] md:max-w-[1130px] grid grid-cols-1 md:grid-cols-[minmax(0,600px)_minmax(0,530px)] md:min-h-[min(610px,78vh)] overflow-hidden border"
        style={{ borderColor: 'var(--border)', borderRadius: 'var(--radius-modal)', boxShadow: 'var(--shadow)' }}
      >
        {/* Left brand plate with subtle topographic relief */}
        <div
          className="relative flex flex-row items-center justify-between gap-3 md:flex-col md:items-stretch md:justify-between px-5 py-4 md:p-10 overflow-hidden"
          style={{ background: 'var(--modal-head)', color: '#f8fafc' }}
        >
          {/* Subtle topographic contour SVG */}
          <svg
            aria-hidden="true"
            viewBox="0 0 600 610"
            preserveAspectRatio="xMidYMid slice"
            className="pointer-events-none absolute inset-0 w-full h-full opacity-[0.16]"
          >
            <g fill="none" stroke="#9ab0a3" strokeWidth="1">
              <path d="M-40 120 C120 40, 260 220, 420 140 C520 90, 580 150, 640 110" />
              <path d="M-40 180 C130 110, 250 280, 430 200 C530 155, 580 210, 640 175" />
              <path d="M-40 245 C140 175, 255 340, 435 265 C540 220, 585 275, 640 245" />
              <path d="M-40 315 C150 245, 265 400, 440 330 C545 290, 595 340, 640 315" />
              <path d="M-40 390 C160 320, 275 465, 445 395 C550 355, 600 405, 640 385" />
              <path d="M-40 465 C170 400, 285 530, 450 465 C555 425, 605 470, 640 455" />
              <circle cx="430" cy="215" r="95" />
              <circle cx="430" cy="215" r="145" />
              <circle cx="170" cy="430" r="110" />
            </g>
          </svg>

          {/* Mobile compact header + Desktop brand mark */}
          <div className="relative z-10 flex items-center gap-3 min-w-0 md:block">
            <div
              className="w-9 h-9 md:w-11 md:h-11 shrink-0 flex items-center justify-center"
              style={{
                background: 'var(--signal)',
                color: 'var(--on-signal)',
                borderRadius: 'var(--radius-sm)',
              }}
            >
              <svg viewBox="0 0 24 24" className="w-4 h-4 md:w-5 md:h-5" fill="none" stroke="currentColor" strokeWidth="2.3">
                <path d="M13 2L4 14h7l-1 8 10-12h-7l0-8z" strokeLinejoin="miter" />
              </svg>
            </div>
            <div className="min-w-0 md:hidden">
              <div className="text-[18px] font-bold tracking-tight leading-tight text-[#f8fafc] truncate">
                Flux Panel
              </div>
              <div className="text-[10.5px] uppercase tracking-[0.12em] text-[#94a3b8] mt-0.5 truncate">
                内核级 · 中转控制台
              </div>
            </div>
          </div>

          {/* Mobile theme toggle */}
          <button
            type="button"
            onClick={onToggleTheme}
            title={theme === 'dark' ? '切换浅色模式' : '切换深色模式'}
            className="relative z-10 md:hidden w-8 h-8 shrink-0 flex items-center justify-center rounded-[3px] border border-white/15 bg-white/10 text-slate-200 cursor-pointer transition"
          >
            {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </button>

          {/* Desktop Display Title */}
          <div className="relative z-10 hidden md:block">
            <h1
              style={{
                fontSize: 'clamp(32px, 3.7vw, 62px)',
                fontWeight: 680,
                letterSpacing: '-0.055em',
                lineHeight: 0.98,
                color: '#f8fafc',
              }}
            >
              Flux Panel
            </h1>
            <div className="flex items-center gap-3 mt-4">
              <span className="inline-block w-[15px] h-[2px]" style={{ background: 'var(--signal)' }} />
              <span
                className="text-[13px] uppercase"
                style={{ letterSpacing: '0.12em', color: '#94a3b8' }}
              >
                内核级 · 中转控制台
              </span>
            </div>
          </div>
        </div>

        {/* Right Form Panel */}
        <div
          className="relative flex items-center justify-center p-5 sm:p-6 md:p-10 md:border-l"
          style={{
            background: 'var(--panel)',
            borderColor: 'var(--border)',
          }}
        >
          <button
            type="button"
            onClick={onToggleTheme}
            title={theme === 'dark' ? '切换浅色模式' : '切换深色模式'}
            className="hidden md:flex absolute top-[18px] right-[18px] w-9 h-9 items-center justify-center rounded-[3px] border cursor-pointer transition"
            style={{
              background: 'var(--surface)',
              borderColor: 'var(--border)',
              color: 'var(--text-dim)',
            }}
          >
            {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </button>

          <div className="w-full max-w-[355px]">
            <div className="mb-5 md:mb-7">
              <h2
                style={{
                  fontSize: 'clamp(24px, 2.3vw, 36px)',
                  fontWeight: 700,
                  letterSpacing: '-0.04em',
                  lineHeight: 1.1,
                }}
              >
                欢迎回来
              </h2>
              <p className="text-[12.5px] md:text-[13px] mt-1.5" style={{ color: 'var(--text-faint)' }}>
                登录以管理节点、隧道与内核转发规则
              </p>
            </div>

            <form onSubmit={handleSubmit} className="space-y-4">
              <div>
                <label className="block text-[12px] font-medium mb-1.5" style={{ color: 'var(--text-dim)' }}>
                  用户名
                </label>
                <input
                  type="text"
                  autoComplete="username"
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  required
                  className="af-input af-input-lg"
                  placeholder="请输入用户名"
                />
              </div>

              <div>
                <label className="block text-[12px] font-medium mb-1.5" style={{ color: 'var(--text-dim)' }}>
                  密码
                </label>
                <input
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                  className="af-input af-input-lg"
                  placeholder="••••••••"
                />
              </div>

              {error && <div className="af-alert err">{error}</div>}

              <button
                type="submit"
                disabled={loading}
                className="af-btn af-btn-lime w-full !h-[44px] !text-[14px] mt-1"
              >
                {loading ? <><Spinner size="sm" /> 正在登录</> : '登录'}
              </button>
            </form>
          </div>
        </div>
      </div>
    </div>
  );
};
