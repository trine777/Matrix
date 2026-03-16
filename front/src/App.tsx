import './i18n';
import { BrowserRouter, Routes, Route, useLocation } from 'react-router-dom';
import { Link } from 'react-router-dom';
import { Sparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import LanguageSwitcher from './components/LanguageSwitcher';
import Sidebar from './components/layout/Sidebar';
import Login from './components/Login';
import Register from './components/Register';
import Pricing from './components/Pricing';
import Home from './components/Home';
import Dashboard from './components/Dashboard';
import Rooms from './components/Rooms';
import RoomDetail from './components/RoomDetail';
import TaskMonitor from './components/TaskMonitor';
import ReviewDashboard from './components/ReviewDashboard';
import Skills from './components/Skills';

function AppContent() {
  const { t } = useTranslation();
  const location = useLocation();

  const appPages = ['/dashboard', '/rooms', '/workflows', '/skills', '/tasks', '/review'];
  const isAppPage = appPages.some(p => location.pathname.startsWith(p));

  if (isAppPage) {
    return (
      <>
        <Sidebar />
        <main className="app-main">
          <Routes>
            <Route path="/dashboard" element={<Dashboard />} />
            <Route path="/rooms" element={<Rooms />} />
            <Route path="/rooms/:roomId" element={<RoomDetail />} />
            <Route path="/skills" element={<Skills />} />
            <Route path="/tasks" element={<TaskMonitor />} />
            <Route path="/tasks/:taskId" element={<TaskMonitor />} />
            <Route path="/review" element={<ReviewDashboard />} />
            <Route path="/review/:taskId" element={<ReviewDashboard />} />
          </Routes>
        </main>
      </>
    );
  }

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

function App() {
  return (
    <BrowserRouter>
      <AppContent />
    </BrowserRouter>
  );
}

export default App;
