import React from 'react';
import { CheckCircle2, Zap, Shield, Crown } from 'lucide-react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';

const Pricing: React.FC = () => {
    const { t } = useTranslation();

    return (
        <div className="pricing-container">
            <div className="pricing-header">
                <h1 className="pricing-title">{t('pricing.titlePart1')} <span className="text-gradient">{t('pricing.titlePart2')}</span></h1>
                <p style={{ color: 'var(--text-secondary)', fontSize: '1.1rem' }}>
                    {t('pricing.subtitle')}
                </p>
            </div>

            <div className="pricing-grid">
                {/* Starter Plan */}
                <div className="glass-panel pricing-card">
                    <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', marginBottom: '1.5rem' }}>
                        <div style={{ padding: '0.5rem', background: 'rgba(59, 130, 246, 0.1)', borderRadius: '10px', color: 'var(--accent-blue)' }}>
                            <Zap size={24} />
                        </div>
                        <h3 className="plan-name" style={{ margin: 0 }}>{t('pricing.starter.name')}</h3>
                    </div>

                    <div className="plan-price">
                        <span className="plan-currency">$</span>0<span className="plan-period">/mo</span>
                    </div>

                    <p style={{ color: 'var(--text-muted)', fontSize: '0.9rem' }}>{t('pricing.starter.desc')}</p>

                    <ul className="plan-features">
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.starter.f1')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.starter.f2')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.starter.f3')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.starter.f4')}</li>
                    </ul>

                    <Link to="/register" className="btn btn-secondary plan-action">{t('pricing.starter.btn')}</Link>
                </div>

                {/* Pro Plan */}
                <div className="glass-panel pricing-card featured">
                    <span className="pricing-badge">{t('pricing.mostPopular')}</span>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', marginBottom: '1.5rem' }}>
                        <div style={{ padding: '0.5rem', background: 'rgba(99, 102, 241, 0.1)', borderRadius: '10px', color: 'var(--accent-indigo)' }}>
                            <Crown size={24} />
                        </div>
                        <h3 className="plan-name" style={{ margin: 0, color: '#fff' }}>{t('pricing.pro.name')}</h3>
                    </div>

                    <div className="plan-price">
                        <span className="plan-currency">$</span>49<span className="plan-period">/mo</span>
                    </div>

                    <p style={{ color: 'var(--text-muted)', fontSize: '0.9rem' }}>{t('pricing.pro.desc')}</p>

                    <ul className="plan-features">
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.pro.f1')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.pro.f2')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.pro.f3')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.pro.f4')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.pro.f5')}</li>
                    </ul>

                    <Link to="/register" className="btn btn-primary plan-action">{t('pricing.pro.btn')}</Link>
                </div>

                {/* Enterprise Plan */}
                <div className="glass-panel pricing-card">
                    <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', marginBottom: '1.5rem' }}>
                        <div style={{ padding: '0.5rem', background: 'rgba(139, 92, 246, 0.1)', borderRadius: '10px', color: 'var(--accent-purple)' }}>
                            <Shield size={24} />
                        </div>
                        <h3 className="plan-name" style={{ margin: 0 }}>{t('pricing.enterprise.name')}</h3>
                    </div>

                    <div className="plan-price">
                        <span className="plan-currency">$</span>199<span className="plan-period">/mo</span>
                    </div>

                    <p style={{ color: 'var(--text-muted)', fontSize: '0.9rem' }}>{t('pricing.enterprise.desc')}</p>

                    <ul className="plan-features">
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.enterprise.f1')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.enterprise.f2')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.enterprise.f3')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.enterprise.f4')}</li>
                        <li className="plan-feature"><CheckCircle2 className="feature-icon" size={18} /> {t('pricing.enterprise.f5')}</li>
                    </ul>

                    <Link to="/contact" className="btn btn-secondary plan-action">{t('pricing.enterprise.btn')}</Link>
                </div>
            </div>
        </div>
    );
};

export default Pricing;
