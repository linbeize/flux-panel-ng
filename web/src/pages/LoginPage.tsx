import React, { useState } from 'react';
import { Moon, Sun } from 'lucide-react';
import { apiFetch, setToken } from '../api';
import { User } from '../types';

interface Props {
  onSuccess: (user: User) => void;
  theme: 'light' | 'dark';
  onToggleTheme: () => void;
}

export const LoginPage: React.FC<Props> = ({ onSuccess, theme, onToggleTheme }) => {
  const [username, setUsername] = useState('admin');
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
      className="min-h-screen flex items-center justify-center p-0 md:p-6"
      style={{ background: 'var(--body-bg)' }}
    >
      <div
        className="w-full max-w-[1130px] grid grid-cols-1 md:grid-cols-[minmax(0,600px)_minmax(0,530px)] md:min-h-[min(610px,78vh)] overflow-hidden md:border"
        style={{ borderColor: 'var(--border)', borderRadius: 'var(--radius-modal)', boxShadow: 'var(--shadow)' }}
      >
        {/* Left brand plate with subtle topographic relief */}
        <div
          className="relative flex flex-col justify-between p-6 md:p-10 min-h-[168px] md:min-h-0 overflow-hidden"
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

          {/* Brand mark */}
          <div className="relative z-10">
            <div
              className="w-11 h-11 flex items-center justify-center"
              style={{
                background: 'var(--signal)',
                color: 'var(--on-signal)',
                borderRadius: 'var(--radius-sm)',
              }}
            >
              <svg viewBox="0 0 24 24" className="w-5 h-5" fill="none" stroke="currentColor" strokeWidth="2.3">
                <path d="M13 2L4 14h7l-1 8 10-12h-7l0-8z" strokeLinejoin="miter" />
              </svg>
            </div>
          </div>

          {/* Display Title */}
          <div className="relative z-10 mt-6 md:mt-0">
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
            <div className="flex items-center gap-3 mt-3 md:mt-4">
              <span className="inline-block w-[15px] h-[2px]" style={{ background: 'var(--signal)' }} />
              <span
                className="text-[12px] md:text-[13px] uppercase"
                style={{ letterSpacing: '0.12em', color: '#94a3b8' }}
              >
                内核级 · 中转控制台
              </span>
            </div>
          </div>
        </div>

        {/* Right Form Panel */}
        <div
          className="relative flex items-center justify-center p-6 md:p-10 md:border-l"
          style={{
            background: 'var(--panel)',
            borderColor: 'var(--border)',
          }}
        >
          <button
            type="button"
            onClick={onToggleTheme}
            title={theme === 'dark' ? '切换浅色模式' : '切换深色模式'}
            className="absolute top-[18px] right-[18px] w-9 h-9 flex items-center justify-center rounded-[3px] border cursor-pointer transition"
            style={{
              background: 'var(--surface)',
              borderColor: 'var(--border)',
              color: 'var(--text-dim)',
            }}
          >
            {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </button>

          <div className="w-full max-w-[355px]">
            <div className="mb-7">
              <h2
                style={{
                  fontSize: 'clamp(27px, 2.3vw, 36px)',
                  fontWeight: 700,
                  letterSpacing: '-0.04em',
                  lineHeight: 1.1,
                }}
              >
                欢迎回来
              </h2>
              <p className="text-[13px] mt-1.5" style={{ color: 'var(--text-faint)' }}>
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
                  value={username}
                  onChange={(e) => setUsername(e.target.value)}
                  required
                  className="af-input af-input-lg"
                  placeholder="admin"
                />
              </div>

              <div>
                <label className="block text-[12px] font-medium mb-1.5" style={{ color: 'var(--text-dim)' }}>
                  密码
                </label>
                <input
                  type="password"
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
                {loading ? '正在登录...' : '登录'}
              </button>
            </form>

            <p className="mt-5 text-[12px] text-center" style={{ color: 'var(--text-faint)' }}>
              默认管理员：<span className="mono font-medium">admin</span> /{' '}
              <span className="mono font-medium">admin123</span>
            </p>
          </div>
        </div>
      </div>
    </div>
  );
};
