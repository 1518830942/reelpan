import { Compass, Film, HardDrive, Home, MessageSquarePlus, Monitor, Moon, Settings, Sun, User } from 'lucide-react';
import { Link, NavLink, useLocation, useNavigate } from 'react-router-dom';
import { useTheme } from '../context/ThemeContext';
import { useUI } from '../context/UIContext';
import { SearchBox } from './SearchBox';

const NAV_ITEMS = [
  { to: '/', label: '首页', icon: Home, end: true },
  { to: '/discovery', label: '发现', icon: Compass, end: false },
  { to: '/search', label: '搜盘', icon: HardDrive, end: false },
  { to: '/me', label: '我的', icon: User, end: false, aliases: ['/library'] },
  { to: '/settings', label: '设置', icon: Settings, end: false },
];

export function Navbar() {
  const { theme, cycleTheme } = useTheme();
  const { openWishModal } = useUI();
  const location = useLocation();
  const navigate = useNavigate();

  const hideTopQuickSearch =
    location.pathname === '/' || location.pathname.startsWith('/search');

  const themeLabel =
    theme === 'light' ? '浅色主题' : theme === 'dark' ? '深色主题' : '跟随系统';

  const handleQuickSearch = (keyword: string, aliases?: string[]) => {
    const qs = new URLSearchParams();
    qs.set('q', keyword);
    if (aliases && aliases.length > 0) {
      qs.set('aliases', aliases.join(','));
    }
    navigate(`/search?${qs.toString()}`);
  };

  return (
    <>
      <header className="sticky top-0 z-30 h-14 w-full border-b border-slate-200/80 bg-white/90 backdrop-blur-md dark:border-slate-800/80 dark:bg-[#0c0e14]/90">
        <div className="mx-auto flex h-full max-w-7xl items-center justify-between gap-3 px-3.5 sm:px-6">
          <div className="flex items-center gap-5 min-w-0">
            <Link
              to="/"
              className="flex shrink-0 items-center gap-2 text-slate-900 dark:text-slate-100"
            >
              <span className="flex h-8 w-8 items-center justify-center rounded-xl bg-brand-600 text-white shadow-sm">
                <Film className="h-4 w-4" />
              </span>
              <span className="text-base font-bold tracking-tight">
                影盘 <span className="font-semibold text-brand-600 dark:text-brand-400">ReelPan</span>
              </span>
            </Link>

            <nav aria-label="主导航" className="hidden items-center gap-1 md:flex">
              {NAV_ITEMS.map((item) => {
                const Icon = item.icon;
                const aliasMatch =
                  'aliases' in item &&
                  item.aliases?.some((p) => location.pathname.startsWith(p));
                return (
                  <NavLink
                    key={item.to}
                    to={item.to}
                    end={item.end}
                    className={({ isActive }) =>
                      `inline-flex items-center gap-1.5 rounded-xl px-3 py-1.5 text-sm font-medium transition-colors ${
                        isActive || aliasMatch
                          ? 'bg-brand-50 text-brand-700 dark:bg-brand-500/15 dark:text-brand-300'
                          : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-slate-800/70 dark:hover:text-slate-100'
                      }`
                    }
                  >
                    <Icon className="h-4 w-4" />
                    <span>{item.label}</span>
                  </NavLink>
                );
              })}
            </nav>
          </div>

          <div className="flex items-center gap-2 min-w-0">
            {!hideTopQuickSearch ? (
              <div className="hidden w-64 lg:w-72 sm:block">
                <SearchBox
                  size="sm"
                  placeholder="快捷搜片 / 搜网盘 (⌘K)"
                  focusPriority={1}
                  enableDropdown={false}
                  onSubmitSearch={handleQuickSearch}
                />
              </div>
            ) : null}

            <button
              type="button"
              onClick={() => openWishModal()}
              className="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-[#141821] dark:text-slate-200 dark:hover:bg-slate-800"
            >
              <MessageSquarePlus className="h-3.5 w-3.5 text-brand-600 dark:text-brand-400" />
              <span>求片登记</span>
            </button>

            <button
              type="button"
              onClick={cycleTheme}
              title={`当前：${themeLabel}（点击切换）`}
              aria-label={`切换深浅色主题，当前为${themeLabel}`}
              className="inline-flex h-9 items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-[#141821] dark:text-slate-200 dark:hover:bg-slate-800"
            >
              {theme === 'light' ? (
                <Sun className="h-4 w-4 text-amber-500" />
              ) : theme === 'dark' ? (
                <Moon className="h-4 w-4 text-brand-400" />
              ) : (
                <Monitor className="h-4 w-4 text-slate-500 dark:text-slate-400" />
              )}
              <span className="hidden lg:inline">{themeLabel}</span>
            </button>
          </div>
        </div>
      </header>

      {/* 手机端底部单手拇指导航栏（仅 < md 显示，杜绝顶栏双行遮挡） */}
      <nav
        aria-label="移动端底部导航"
        className="fixed bottom-0 left-0 right-0 z-30 flex h-14 items-center justify-around border-t border-slate-200/90 bg-white/95 px-1 backdrop-blur-md md:hidden dark:border-slate-800/90 dark:bg-[#0c0e14]/95"
      >
        {NAV_ITEMS.map((item) => {
          const Icon = item.icon;
          const aliasMatch =
            'aliases' in item &&
            item.aliases?.some((p) => location.pathname.startsWith(p));
          return (
            <NavLink
              key={item.to}
              to={item.to}
              end={item.end}
              className={({ isActive }) =>
                `flex flex-1 flex-col items-center justify-center gap-0.5 py-1.5 text-[11px] font-medium transition-colors ${
                  isActive || aliasMatch
                    ? 'text-brand-600 dark:text-brand-400'
                    : 'text-slate-500 dark:text-slate-400'
                }`
              }
            >
              <Icon className="h-4 w-4" />
              <span>{item.label}</span>
            </NavLink>
          );
        })}
      </nav>
    </>
  );
}
