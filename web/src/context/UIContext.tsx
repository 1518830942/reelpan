import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from 'react';

interface UIContextValue {
  isModalOpen: boolean;
  registerModalOpen: () => () => void;
  registerSearchInput: (el: HTMLInputElement | null, priority?: number) => () => void;
  focusActiveSearch: () => boolean;
  wishModalOpen: boolean;
  initialWishTitle: string;
  openWishModal: (prefillTitle?: string) => void;
  closeWishModal: () => void;
  logWatchedModalOpen: boolean;
  initialLogWatchedTitle: string;
  openLogWatchedModal: (prefillTitle?: string) => void;
  closeLogWatchedModal: () => void;
}

const UIContext = createContext<UIContextValue>({
  isModalOpen: false,
  registerModalOpen: () => () => {},
  registerSearchInput: () => () => {},
  focusActiveSearch: () => false,
  wishModalOpen: false,
  initialWishTitle: '',
  openWishModal: () => {},
  closeWishModal: () => {},
  logWatchedModalOpen: false,
  initialLogWatchedTitle: '',
  openLogWatchedModal: () => {},
  closeLogWatchedModal: () => {},
});

export function UIProvider({ children }: { children: React.ReactNode }) {
  const [modalCount, setModalCount] = useState(0);
  const [wishModalOpen, setWishModalOpen] = useState(false);
  const [initialWishTitle, setInitialWishTitle] = useState('');
  const [logWatchedModalOpen, setLogWatchedModalOpen] = useState(false);
  const [initialLogWatchedTitle, setInitialLogWatchedTitle] = useState('');
  const searchEntriesRef = useRef<
    Array<{ id: number; el: HTMLInputElement; priority: number }>
  >([]);
  const entryIdRef = useRef(1);

  const registerModalOpen = useCallback(() => {
    setModalCount((c) => c + 1);
    return () => {
      setModalCount((c) => Math.max(0, c - 1));
    };
  }, []);

  const registerSearchInput = useCallback(
    (el: HTMLInputElement | null, priority = 1) => {
      if (!el) return () => {};
      const id = entryIdRef.current++;
      searchEntriesRef.current.push({ id, el, priority });
      return () => {
        searchEntriesRef.current = searchEntriesRef.current.filter(
          (item) => item.id !== id
        );
      };
    },
    []
  );

  const focusActiveSearch = useCallback((): boolean => {
    const alive = searchEntriesRef.current
      .filter((item) => item.el && item.el.isConnected)
      .sort((a, b) => b.priority - a.priority);
    if (alive.length === 0) return false;
    const target = alive[0].el;
    target.focus();
    target.select?.();
    return true;
  }, []);

  const openWishModal = useCallback((prefillTitle = '') => {
    setInitialWishTitle(prefillTitle);
    setWishModalOpen(true);
  }, []);

  const closeWishModal = useCallback(() => {
    setWishModalOpen(false);
    setInitialWishTitle('');
  }, []);

  const openLogWatchedModal = useCallback((prefillTitle = '') => {
    setInitialLogWatchedTitle(prefillTitle);
    setLogWatchedModalOpen(true);
  }, []);

  const closeLogWatchedModal = useCallback(() => {
    setLogWatchedModalOpen(false);
    setInitialLogWatchedTitle('');
  }, []);

  const isModalOpen = modalCount > 0 || wishModalOpen || logWatchedModalOpen;

  // 全局 / 或 ⌘K / Ctrl+K 聚焦搜索框（弹窗或抽屉打开时自动暂停）
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (isModalOpen) return;
      if (e.isComposing || e.keyCode === 229) return;

      const isCmdK = (e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k';
      if (isCmdK) {
        e.preventDefault();
        focusActiveSearch();
        return;
      }

      if (e.key === '/' && !e.metaKey && !e.ctrlKey && !e.altKey) {
        const active = document.activeElement as HTMLElement | null;
        const tag = active?.tagName?.toLowerCase();
        if (
          tag === 'input' ||
          tag === 'textarea' ||
          tag === 'select' ||
          active?.isContentEditable
        ) {
          return;
        }
        if (focusActiveSearch()) {
          e.preventDefault();
        }
      }
    };

    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [isModalOpen, focusActiveSearch]);

  return (
    <UIContext.Provider
      value={{
        isModalOpen,
        registerModalOpen,
        registerSearchInput,
        focusActiveSearch,
        wishModalOpen,
        initialWishTitle,
        openWishModal,
        closeWishModal,
        logWatchedModalOpen,
        initialLogWatchedTitle,
        openLogWatchedModal,
        closeLogWatchedModal,
      }}
    >
      {children}
    </UIContext.Provider>
  );
}

export function useUI() {
  return useContext(UIContext);
}

export function useModalRegistration(active: boolean) {
  const { registerModalOpen } = useUI();
  useEffect(() => {
    if (!active) return;
    return registerModalOpen();
  }, [active, registerModalOpen]);
}
