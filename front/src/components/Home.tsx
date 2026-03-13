import React from 'react';
import { ArrowRight, Bot, Cpu, Gauge } from 'lucide-react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';

// Simple Sparkles component
const Sparkles = ({ size = 24 }: { size?: number }) => (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
        <path d="m12 3-1.912 5.813a2 2 0 0 1-1.275 1.275L3 12l5.813 1.912a2 2 0 0 1 1.275 1.275L12 21l1.912-5.813a2 2 0 0 1 1.275-1.275L21 12l-5.813-1.912a2 2 0 0 1-1.275-1.275L12 3Z" />
        <path d="M5 3v4" />
        <path d="M19 17v4" />
        <path d="M3 5h4" />
        <path d="M17 19h4" />
    </svg>
);

const Home: React.FC = () => {
    const { t } = useTranslation();

    return (
        <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', minHeight: 'calc(100vh - 80px)', paddingTop: '80px', paddingBottom: '4rem' }}>
            <div style={{ textAlign: 'center', maxWidth: '800px', padding: '0 2rem' }}>
                <div style={{ display: 'inline-flex', alignItems: 'center', gap: '0.5rem', padding: '0.5rem 1rem', background: 'var(--bg-surface)', border: '1px solid var(--border-light)', borderRadius: '50px', marginBottom: '2rem', fontSize: '0.9rem', color: 'var(--accent-blue)', animation: 'fade-in 1s ease forwards' }}>
                    <Sparkles size={16} /> {t('home.pill')}
                </div>

                <h1 style={{ fontSize: '4.5rem', lineHeight: '1.2', marginBottom: '1.5rem', animation: 'float-up 0.8s cubic-bezier(0.16, 1, 0.3, 1) forwards' }}>
                    {t('home.titlePart1')} <br />
                    <span className="text-gradient">{t('home.titlePart2')}</span>
                </h1>

                <p style={{ fontSize: '1.25rem', color: 'var(--text-secondary)', marginBottom: '3rem', maxWidth: '600px', margin: '0 auto 3rem', animation: 'float-up 0.8s cubic-bezier(0.16, 1, 0.3, 1) forwards', animationDelay: '0.1s', opacity: 0 }}>
                    {t('home.subtitle')}
                </p>

                <div style={{ display: 'flex', gap: '1rem', justifyContent: 'center', animation: 'float-up 0.8s cubic-bezier(0.16, 1, 0.3, 1) forwards', animationDelay: '0.2s', opacity: 0 }}>
                    <Link to="/register" className="btn btn-primary" style={{ padding: '1rem 2rem', fontSize: '1.1rem' }}>
                        {t('home.startBtn')} <ArrowRight size={20} />
                    </Link>
                    <Link to="/pricing" className="btn btn-secondary" style={{ padding: '1rem 2rem', fontSize: '1.1rem' }}>
                        {t('home.pricingBtn')}
                    </Link>
                </div>
            </div>

            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(280px, 1fr))', gap: '2rem', width: '100%', maxWidth: '1200px', margin: '6rem auto 0', padding: '0 2rem', animation: 'float-up 0.8s cubic-bezier(0.16, 1, 0.3, 1) forwards', animationDelay: '0.3s', opacity: 0 }}>
                <div className="glass-panel" style={{ padding: '2rem' }}>
                    <Bot size={32} color="var(--accent-blue)" style={{ marginBottom: '1rem' }} />
                    <h3 style={{ fontSize: '1.3rem', marginBottom: '0.75rem' }}>{t('home.feature1.title')}</h3>
                    <p style={{ color: 'var(--text-secondary)', fontSize: '0.95rem' }}>{t('home.feature1.desc')}</p>
                </div>
                <div className="glass-panel" style={{ padding: '2rem' }}>
                    <Cpu size={32} color="var(--accent-purple)" style={{ marginBottom: '1rem' }} />
                    <h3 style={{ fontSize: '1.3rem', marginBottom: '0.75rem' }}>{t('home.feature2.title')}</h3>
                    <p style={{ color: 'var(--text-secondary)', fontSize: '0.95rem' }}>{t('home.feature2.desc')}</p>
                </div>
                <div className="glass-panel" style={{ padding: '2rem' }}>
                    <Gauge size={32} color="var(--accent-pink)" style={{ marginBottom: '1rem' }} />
                    <h3 style={{ fontSize: '1.3rem', marginBottom: '0.75rem' }}>{t('home.feature3.title')}</h3>
                    <p style={{ color: 'var(--text-secondary)', fontSize: '0.95rem' }}>{t('home.feature3.desc')}</p>
                </div>
            </div>
        </div>
    );
};

export default Home;
