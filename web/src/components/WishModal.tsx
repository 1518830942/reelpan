import React, { useEffect, useRef, useState } from 'react';
import { MessageSquarePlus, X } from 'lucide-react';
import { createWish } from '../api';
import { useToast } from '../context/ToastContext';
import { useUI } from '../context/UIContext';

export const WISH_CREATED_EVENT = 'reelpan:wish-created';

export function WishModal() {
  const { wishModalOpen, initialWishTitle, closeWishModal } = useUI();
  const { showToast } = useToast();
  const [title, setTitle] = useState('');
  const [note, setNote] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const titleInputRef = useRef<HTMLInputElement>(null);
  const composingRef = useRef(false);

  useEffect(() => {
    if (wishModalOpen) {
      setTitle(initialWishTitle || '');
      setNote('');
      window.setTimeout(() => {
        titleInputRef.current?.focus();
      }, 30);
    }
  }, [wishModalOpen, initialWishTitle]);

  useEffect(() => {
    if (!wishModalOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        closeWishModal();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [wishModalOpen, closeWishModal]);

  if (!wishModalOpen) return null;

  const submitNow = async () => {
    const cleanTitle = (titleInputRef.current?.value ?? title).trim();
    if (!cleanTitle) {
      showToast('请填写想找的影视名称', 'info');
      titleInputRef.current?.focus();
      return;
    }
    if (submitting) return;
    setSubmitting(true);
    try {
      const res = await createWish({ title: cleanTitle, note: note.trim() });
      window.dispatchEvent(
        new CustomEvent(WISH_CREATED_EVENT, { detail: res.item })
      );
      showToast(`已登记求片「${cleanTitle}」`, 'success');
      closeWishModal();
    } catch (err) {
      showToast(
        err instanceof Error ? err.message : '登记求片失败，请稍后重试',
        'error'
      );
    } finally {
      setSubmitting(false);
    }
  };

  const handleTitleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    const isIME =
      composingRef.current || e.nativeEvent.isComposing || e.keyCode === 229;
    if (e.key === 'Enter') {
      e.preventDefault();
      if (isIME) return;
      void submitNow();
    }
  };

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="求片登记"
      onClick={closeWishModal}
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-sm"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-5 shadow-2xl dark:border-slate-800 dark:bg-[#141821]"
      >
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-base font-semibold text-slate-900 dark:text-slate-100">
            <MessageSquarePlus className="h-5 w-5 text-brand-600 dark:text-brand-400" />
            <span>求片登记</span>
          </div>
          <button
            type="button"
            onClick={closeWishModal}
            aria-label="关闭求片登记弹窗"
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-slate-200 text-slate-500 hover:bg-slate-100 dark:border-slate-700 dark:text-slate-400 dark:hover:bg-slate-800"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
        <p className="mt-1.5 text-xs text-slate-500 dark:text-slate-400">
          记录暂时没找到理想画质或网盘的影片，随时可在「片单 · 求片清单」一键重搜。
        </p>

        <form
          onSubmit={(e) => {
            e.preventDefault();
            void submitNow();
          }}
          className="mt-4 space-y-3.5"
        >
          <div>
            <label
              htmlFor="wish-title-input"
              className="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
            >
              影片名称
            </label>
            <input
              id="wish-title-input"
              ref={titleInputRef}
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              onCompositionStart={() => {
                composingRef.current = true;
              }}
              onCompositionEnd={(e) => {
                composingRef.current = false;
                setTitle(e.currentTarget.value);
              }}
              onKeyDown={handleTitleKeyDown}
              placeholder="例如：控方证人 (1957)"
              className="w-full rounded-xl border border-slate-300 bg-white px-3.5 py-2.5 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none focus:ring-2 focus:ring-brand-500/20 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
            />
          </div>

          <div>
            <label
              htmlFor="wish-note-input"
              className="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
            >
              期望网盘或画质备注（可选）
            </label>
            <textarea
              id="wish-note-input"
              rows={2}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="例如：希望找夸克或百度 4K 中字原盘"
              className="w-full rounded-xl border border-slate-300 bg-white px-3.5 py-2 text-base text-slate-900 placeholder:text-slate-400 focus:border-brand-500 focus:outline-none focus:ring-2 focus:ring-brand-500/20 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-100"
            />
          </div>

          <div className="flex items-center justify-end gap-2 pt-1">
            <button
              type="button"
              onClick={closeWishModal}
              className="rounded-xl border border-slate-200 px-4 py-2 text-sm font-medium text-slate-600 hover:bg-slate-50 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
            >
              取消
            </button>
            <button
              type="submit"
              disabled={submitting}
              className="rounded-xl bg-brand-600 px-4 py-2 text-sm font-semibold text-white shadow-sm hover:bg-brand-700 disabled:opacity-60"
            >
              {submitting ? '保存中…' : '登记到求片清单'}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
