import React from 'react';
import { Link, useLocation } from 'react-router-dom';
import { Sparkles, LayoutDashboard, DoorOpen, Wrench, Activity, ClipboardCheck } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import LanguageSwitcher from '../LanguageSwitcher';

const SidebarLink: React.FC<{ to: string; icon: React.ReactNode; label: string; active: boolean }> = ({ to, icon, label, active }) => (
    <Link to={to} className={`sidebar-link ${active ? 'active' : ''}`}>
        {icon}
        <span>{label}</span>
    </Link>
);

const Sidebar: React.FC = () => {
    const { t } = useTranslation();
    const location = useLocation();

    return (
        <aside className="sidebar">
            <Link to="/dashboard" className="sidebar-brand">
                <Sparkles size={22} />
                <span>Matrix<span style={{ color: 'var(--accent-blue)' }}>OS</span></span>
            </Link>
            <nav className="sidebar-nav">
                <SidebarLink to="/dashboard" icon={<LayoutDashboard size={18} />} label={t('sidebar.dashboard')} active={location.pathname === '/dashboard'} />
                <SidebarLink to="/rooms" icon={<DoorOpen size={18} />} label={t('sidebar.rooms')} active={location.pathname.startsWith('/rooms')} />
                <SidebarLink to="/skills" icon={<Wrench size={18} />} label={t('sidebar.skills')} active={location.pathname.startsWith('/skills')} />
                <SidebarLink to="/tasks" icon={<Activity size={18} />} label={t('sidebar.tasks')} active={location.pathname.startsWith('/tasks')} />
                <SidebarLink to="/review" icon={<ClipboardCheck size={18} />} label={t('sidebar.review')} active={location.pathname.startsWith('/review')} />
            </nav>
            <div className="sidebar-footer">
                <LanguageSwitcher />
            </div>
        </aside>
    );
};

export default Sidebar;
