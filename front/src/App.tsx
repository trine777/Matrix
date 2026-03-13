import './i18n';
import React from 'react';
import { BrowserRouter, Routes, Route, Link, useLocation } from 'react-router-dom';
import { Sparkles, LayoutDashboard, DoorOpen, Activity, ClipboardCheck } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import LanguageSwitcher from './components/LanguageSwitcher';
import Login from './components/Login';
import Register from './components/Register';
import Pricing from './components/Pricing';
import Home from './components/Home';
import Dashboard from './components/Dashboard';
import Rooms from './components/Rooms';
import RoomDetail from './components/RoomDetail';
import TaskMonitor from './components/TaskMonitor';
import ReviewDashboard from './components/ReviewDashboard';

function AppContent() {
  const { t } = useTranslation();
  const location = useLocation();

  // Pages that show the sidebar (authenticated/functional pages)
  const appPages = ['/dashboard', '/rooms', '/workflows', '/tasks', '/review'];
  const isAppPage = appPages.some(p => location.pathname.startsWith(p));

  if (isAppPage) {
    return (
      <>
        {/* Sidebar */}
        <aside className="sidebar">
          <Link to="/dashboard" className="sidebar-brand">
            <Sparkles size={22} />
            <span>Matrix<span style={{ color: 'var(--accent-blue)' }}>OS</span></span>
          </Link>
          <nav className="sidebar-nav">
            <SidebarLink to="/dashboard" icon={<LayoutDashboard size={18} />} label={t('sidebar.dashboard')} active={location.pathname === '/dashboard'} />
            <SidebarLink to="/rooms" icon={<DoorOpen size={18} />} label={t('sidebar.rooms')} active={location.pathname === '/rooms'} />
            <SidebarLink to="/tasks" icon={<Activity size={18} />} label={t('sidebar.tasks')} active={location.pathname.startsWith('/tasks')} />
            <SidebarLink to="/review" icon={<ClipboardCheck size={18} />} label={t('sidebar.review')} active={location.pathname.startsWith('/review')} />
          </nav>
          <div className="sidebar-footer">
            <LanguageSwitcher />
          </div>
        </aside>

        {/* Main Content */}
        <main className="app-main">
          <Routes>
            <Route path="/dashboard" element={<Dashboard />} />
            <Route path="/rooms" element={<Rooms />} />
            <Route path="/rooms/:roomId" element={<RoomDetail />} />
            <Route path="/tasks" element={<TaskMonitor />} />
            <Route path="/tasks/:taskId" element={<TaskMonitor />} />
            <Route path="/review" element={<ReviewDashboard />} />
            <Route path="/review/:taskId" element={<ReviewDashboard />} />
          </Routes>
        </main>
      </>
    );
  }

  // Public / marketing pages — top navbar
  return (
    <>
      <div className="app-bg"></div>
      <nav className="navbar">
        <Link to="/" className="nav-brand">
          <Sparkles className="text-accent-blue" size={24} />
          <span>Matrix<span style={{ color: 'var(--accent-blue)' }}>OS</span></span>
        </Link>
        <div className="nav-links">
          <LanguageSwitcher />
          <Link to="/pricing" className="nav-link">{t('nav.pricing')}</Link>
          <Link to="/login" className="nav-link">{t('nav.signIn')}</Link>
          <Link to="/dashboard" className="btn btn-primary" style={{ padding: '0.6rem 1.2rem' }}>
            {t('nav.getStarted')}
          </Link>
        </div>
      </nav>

      <main>
        <Routes>
          <Route path="/" element={<Home />} />
          <Route path="/login" element={<Login />} />
          <Route path="/register" element={<Register />} />
          <Route path="/pricing" element={<Pricing />} />
        </Routes>
      </main>
    </>
  );
}

function SidebarLink({ to, icon, label, active }: { to: string; icon: React.ReactNode; label: string; active: boolean }) {
  return (
    <Link to={to} className={`sidebar-link ${active ? 'active' : ''}`}>
      {icon}
      <span>{label}</span>
    </Link>
  );
}

function App() {
  return (
    <BrowserRouter>
      <AppContent />
    </BrowserRouter>
  );
}

export default App;
