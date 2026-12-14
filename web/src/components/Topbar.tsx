import React from 'react';
import { Menu, Moon, Sun } from 'lucide-react';

interface TopbarProps {
  title: string;
  subtitle: string;
  actions?: React.ReactNode;
  theme: 'light' | 'dark';
  onToggleTheme: () => void;
  onOpenMenu: () => void;
}

export const Topbar: React.FC<TopbarProps> = ({
  title,
  subtitle,
  actions,
  theme,
  onToggleTheme,
  onOpenMenu,
}) => {
  return (
    <header
      className="flex items-center justify-between gap-2 sm:gap-4 border-b px-3.5 sm:px-5 md:px-10 h-[60px] md:h-[94px]"
      style={{
        background: 'var(--body-bg)',
        borderColor: 'var(--border)',
      }}
    >
      <div className="flex items-center gap-3 min-w-0">
        <button
          onClick={onOpenMenu}
          className="md:hidden af-icon-btn border"
          style={{ borderColor: 'var(--border)', background: 'var(--panel)' }}
          aria-label="打开菜单"
        >
          <Menu className="h-4 w-4" />
        </button>
        <div className="min-w-0">
          <h1
            className="font-bold truncate"
            style={{
              fontSize: 'clamp(20px, 2.1vw, 32px)',
              fontWeight: 720,
              letterSpacing: '-0.045em',
              lineHeight: 1.15,
            }}
          >
            {title}
          </h1>
          <p className="hidden md:block text-[12px] mt-1 truncate" style={{ color: 'var(--text-faint)' }}>
            {subtitle}
          </p>
        </div>
      </div>

      <div className="flex items-center gap-2 shrink-0">
        {actions}
        <button
          onClick={onToggleTheme}
          title={theme === 'dark' ? '切换浅色模式' : '切换深色模式'}
          className="flex items-center justify-center w-9 h-9 rounded-[3px] border transition cursor-pointer"
          style={{
            background: 'var(--panel)',
            borderColor: 'var(--border)',
            color: 'var(--text-dim)',
          }}
        >
          {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
        </button>
      </div>
    </header>
  );
};
