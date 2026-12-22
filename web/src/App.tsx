import React, { Suspense } from 'react';
import {
  BrowserRouter,
  Navigate,
  Route,
  Routes,
  useLocation,
  useParams,
} from 'react-router-dom';
import { Loader2 } from 'lucide-react';
import { LogWatchedModal } from './components/LogWatchedModal';
import { Navbar } from './components/Navbar';
import { WishModal } from './components/WishModal';
import { ThemeProvider } from './context/ThemeContext';
import { ToastProvider } from './context/ToastContext';
import { UIProvider } from './context/UIContext';

const HomePage = React.lazy(() => import('./pages/HomePage'));
const DiscoveryPage = React.lazy(() => import('./pages/DiscoveryPage'));
const SearchPage = React.lazy(() => import('./pages/SearchPage'));
const ResourceDetailPage = React.lazy(
  () => import('./pages/ResourceDetailPage')
);
const LibraryPage = React.lazy(() => import('./pages/LibraryPage'));
const SettingsPage = React.lazy(() => import('./pages/SettingsPage'));

function ResourceLegacyRedirect() {
  const { id } = useParams<{ id: string }>();
  const location = useLocation();
  return (
    <Navigate
      to={`/res/${encodeURIComponent(id || '')}${location.search}`}
      state={location.state}
      replace
    />
  );
}

function RouteLoadingFallback() {
  return (
    <div className="flex items-center justify-center py-20 text-sm text-slate-500 dark:text-slate-400">
      <Loader2 className="mr-2 h-4 w-4 animate-spin text-brand-500" />
      <span>正在载入页面…</span>
    </div>
  );
}

export function AppShell() {
  return (
    <ThemeProvider>
      <ToastProvider>
        <UIProvider>
          <div className="flex min-h-screen w-full max-w-full flex-col">
            <Navbar />
            <main className="w-full flex-1 pb-20 md:pb-10">
              <Suspense fallback={<RouteLoadingFallback />}>
                <Routes>
                  <Route path="/" element={<HomePage />} />
                  <Route path="/discovery" element={<DiscoveryPage />} />
                  <Route path="/search" element={<SearchPage />} />
                  <Route path="/res/:id" element={<ResourceDetailPage />} />
                  <Route
                    path="/resource/:id"
                    element={<ResourceLegacyRedirect />}
                  />
                  <Route path="/me" element={<LibraryPage />} />
                  <Route path="/library" element={<LibraryPage />} />
                  <Route path="/settings" element={<SettingsPage />} />
                  <Route path="*" element={<Navigate to="/" replace />} />
                </Routes>
              </Suspense>
            </main>
            <WishModal />
            <LogWatchedModal />
          </div>
        </UIProvider>
      </ToastProvider>
    </ThemeProvider>
  );
}

export default function App() {
  return (
    <BrowserRouter>
      <AppShell />
    </BrowserRouter>
  );
}
