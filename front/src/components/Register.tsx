import React, { useState } from 'react';
import { Mail, Lock, User, Sparkles, ArrowRight } from 'lucide-react';
import { Link, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';

const Register: React.FC = () => {
    const { t } = useTranslation();
    const [name, setName] = useState('');
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const navigate = useNavigate();

    const handleRegister = (e: React.FormEvent) => {
        e.preventDefault();
        navigate('/pricing');
    };

    return (
        <div className="auth-container">
            <div className="glass-panel auth-card" style={{ animationDelay: '0.1s' }}>
                <div className="auth-header">
                    <div className="auth-logo">
                        <Sparkles size={28} />
                    </div>
                    <h1 className="auth-title">{t('auth.register.title')}</h1>
                    <p className="auth-subtitle">{t('auth.register.subtitle')}</p>
                </div>

                <form onSubmit={handleRegister}>
                    <div className="form-group">
                        <label className="form-label" htmlFor="name">{t('auth.register.nameLabel')}</label>
                        <input
                            className="form-input"
                            type="text"
                            id="name"
                            placeholder={t('auth.register.namePlaceholder')}
                            value={name}
                            onChange={(e) => setName(e.target.value)}
                            required
                        />
                        <User className="form-icon" size={18} />
                    </div>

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

                    <button type="submit" className="btn btn-primary" style={{ width: '100%', padding: '1rem', marginTop: '1rem' }}>
                        {t('auth.register.submit')} <ArrowRight size={18} />
                    </button>
                </form>

                <div className="auth-footer">
                    {t('auth.register.hasAccount')} <Link to="/login" className="auth-link">{t('auth.register.signIn')}</Link>
                </div>
            </div>
        </div>
    );
};

export default Register;
