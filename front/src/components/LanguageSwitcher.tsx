import React from 'react';
import { useTranslation } from 'react-i18next';
import { Globe } from 'lucide-react';

const LanguageSwitcher: React.FC = () => {
    const { i18n } = useTranslation();
    const isChinese = i18n.language.startsWith('zh');

    const toggleLanguage = () => {
        i18n.changeLanguage(isChinese ? 'en' : 'zh');
    };

    return (
        <button
            onClick={toggleLanguage}
            className="lang-switcher"
            aria-label="Switch language"
        >
            <Globe size={16} />
            <span>{isChinese ? '中文' : 'EN'}</span>
        </button>
    );
};

export default LanguageSwitcher;
