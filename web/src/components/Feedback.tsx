import React, { useEffect, useState } from 'react';
import { createPortal } from 'react-dom';
import { AlertCircle, CheckCircle2, Info, X } from 'lucide-react';
import { Modal } from './Modal';

type ToastType = 'ok' | 'err' | 'info';

interface ToastItem {
  id: number;
  message: string;
  type: ToastType;
}

type ToastListener = (items: ToastItem[]) => void;

let toastIdSeq = 1;
let toastQueue: ToastItem[] = [];
const toastListeners = new Set<ToastListener>();

function emitToasts() {
  const snap = [...toastQueue];
  toastListeners.forEach((fn) => fn(snap));
}

export function toast(message: string, type: ToastType = 'ok') {
  const id = toastIdSeq++;
  toastQueue = [...toastQueue.slice(-3), { id, message, type }];
  emitToasts();
  window.setTimeout(() => {
    toastQueue = toastQueue.filter((t) => t.id !== id);
    emitToasts();
  }, 2400);
}

export const ToastViewport: React.FC = () => {
  const [items, setItems] = useState<ToastItem[]>([]);

  useEffect(() => {
    toastListeners.add(setItems);
    return () => {
      toastListeners.delete(setItems);
    };
  }, []);

  if (items.length === 0) return null;

  return createPortal(
    <div
      className="fixed top-4 right-4 z-[70] flex flex-col gap-2 max-w-[calc(100vw-2rem)] w-80 pointer-events-none"
      aria-live="polite"
    >
      {items.map((item) => {
        const iconColor =
          item.type === 'err' ? 'var(--err)' : item.type === 'info' ? 'var(--signal)' : 'var(--ok)';
        return (
          <div
            key={item.id}
            className="pointer-events-auto flex items-center gap-2.5 px-3.5 py-2.5 border text-[12.5px] af-modal-enter"
            style={{
              background: 'var(--panel)',
              borderColor: 'var(--border)',
              borderRadius: 'var(--radius)',
              boxShadow: 'var(--shadow)',
              color: 'var(--text)',
            }}
          >
            <span className="shrink-0" style={{ color: iconColor }}>
              {item.type === 'err' ? (
                <AlertCircle className="h-4 w-4" />
              ) : item.type === 'info' ? (
                <Info className="h-4 w-4" />
              ) : (
                <CheckCircle2 className="h-4 w-4" />
              )}
            </span>
            <span className="flex-1 min-w-0 break-words leading-snug">{item.message}</span>
            <button
              type="button"
              onClick={() => {
                toastQueue = toastQueue.filter((t) => t.id !== item.id);
                emitToasts();
              }}
              className="opacity-60 hover:opacity-100 cursor-pointer shrink-0"
              aria-label="关闭提示"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        );
      })}
    </div>,
    document.body
  );
};

interface ConfirmOptions {
  title: string;
  message: string;
  confirmText?: string;
  cancelText?: string;
  danger?: boolean;
}

interface ConfirmState extends ConfirmOptions {
  resolve: (ok: boolean) => void;
}

let confirmListener: ((state: ConfirmState | null) => void) | null = null;

export function confirmDialog(opts: ConfirmOptions): Promise<boolean> {
  return new Promise((resolve) => {
    if (!confirmListener) {
      resolve(window.confirm(opts.message));
      return;
    }
    confirmListener({ ...opts, resolve });
  });
}

export const ConfirmViewport: React.FC = () => {
  const [state, setState] = useState<ConfirmState | null>(null);

  useEffect(() => {
    confirmListener = setState;
    return () => {
      if (confirmListener === setState) confirmListener = null;
    };
  }, []);

  const finish = (ok: boolean) => {
    if (!state) return;
    const { resolve } = state;
    setState(null);
    resolve(ok);
  };

  return (
    <Modal open={Boolean(state)} title={state?.title || '确认操作'} onClose={() => finish(false)} maxWidth="max-w-sm">
      {state && (
        <div className="space-y-4">
          <p className="text-[13px] leading-relaxed" style={{ color: 'var(--text-dim)' }}>
            {state.message}
          </p>
          <div className="flex justify-end gap-2 pt-2 border-t" style={{ borderColor: 'var(--border-soft)' }}>
            <button type="button" onClick={() => finish(false)} className="af-btn af-btn-outline af-btn-sm">
              {state.cancelText || '取消'}
            </button>
            <button
              type="button"
              onClick={() => finish(true)}
              className="af-btn af-btn-sm font-semibold"
              style={
                state.danger
                  ? { background: 'var(--err)', color: '#ffffff' }
                  : { background: 'var(--signal)', color: 'var(--on-signal)' }
              }
            >
              {state.confirmText || '确认'}
            </button>
          </div>
        </div>
      )}
    </Modal>
  );
};
