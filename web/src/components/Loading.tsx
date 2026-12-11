import React from 'react';

export const Spinner: React.FC<{ size?: 'sm' | 'md' | 'lg' }> = ({ size = 'md' }) => (
  <span
    role="status"
    aria-label="加载中"
    className={`af-spinner ${size === 'sm' ? 'af-spinner-sm' : size === 'lg' ? 'af-spinner-lg' : ''}`}
  />
);

export const Splash: React.FC<{ text?: string }> = ({ text = '正在加载控制台...' }) => (
  <div className="af-splash">
    <div className="af-splash-bar">
      <span />
    </div>
    <div>{text}</div>
  </div>
);

export const PageLoader: React.FC = () => (
  <div className="flex-1 flex items-center justify-center py-24 af-delayed">
    <Spinner size="lg" />
  </div>
);

const WIDTHS = ['70%', '50%', '85%', '40%', '60%', '75%'];

/** Shimmering placeholder rows to render inside a <tbody> while data loads. */
export const TableSkeleton: React.FC<{ cols: number; rows?: number }> = ({ cols, rows = 4 }) => (
  <>
    {Array.from({ length: rows }).map((_, r) => (
      <tr key={r} aria-hidden="true">
        {Array.from({ length: cols }).map((_, c) => (
          <td key={c} className="py-3">
            <span className="af-skeleton" style={{ width: WIDTHS[(r + c) % WIDTHS.length] }} />
          </td>
        ))}
      </tr>
    ))}
  </>
);
