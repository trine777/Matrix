import React, { useState } from 'react';
import { Mail, Lock, Sparkles, ArrowRight } from 'lucide-react';
import { Link, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';

const Login: React.FC = () => {
    const { t } = useTranslation();
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const navigate = useNavigate();

    const handleLogin = (e: React.FormEvent) => {
        e.preventDefault();
        navigate('/dashboard');
    };

    return (
        <div className="auth-container">
            <div className="glass-panel auth-card">
                <div className="auth-header">
                    <div className="auth-logo">
                        <Sparkles size={28} />
                    </div>
                    <h1 className="auth-title">{t('auth.login.title')}</h1>
                    <p className="auth-subtitle">{t('auth.login.subtitle')}</p>
                </div>

                <form onSubmit={handleLogin}>
                    <div className="form-group">
                        <label className="form-label" htmlFor="email">{t('auth.login.emailLabel')}</label>
                        <input
                            className="form-input"
                            type="email"
                            id="email"
                            placeholder={t('auth.login.emailPlaceholder')}
                            value={email}
                            onChange={(e) => setEmail(e.target.value)}
                            required
                        />
                        <Mail className="form-icon" size={18} />
                    </div>

                    <div className="form-group">
                        <label className="form-label" htmlFor="password">{t('auth.login.passwordLabel')}</label>
                        <input
                            className="form-input"
                            type="password"
                            id="password"
                            placeholder="••••••••"
                            value={password}
                            onChange={(e) => setPassword(e.target.value)}
                            required
                        />
                        <Lock className="form-icon" size={18} />
                    </div>

                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '2rem' }}>
                        <label style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', fontSize: '0.85rem', color: 'var(--text-secondary)' }}>
                            <input type="checkbox" style={{ accentColor: 'var(--accent-indigo)' }} />
                            {t('auth.login.rememberMe')}
                        </label>
                        <a href="#" className="auth-link" style={{ fontSize: '0.85rem' }}>{t('auth.login.forgotPassword')}</a>
                    </div>

                    <button type="submit" className="btn btn-primary" style={{ width: '100%', padding: '1rem' }}>
                        {t('auth.login.submit')} <ArrowRight size={18} />
                    </button>
                </form>

                <div className="auth-footer">
                    {t('auth.login.noAccount')} <Link to="/register" className="auth-link">{t('auth.login.createOne')}</Link>
                </div>
            </div>
        </div>
    );
};

export default Login;
