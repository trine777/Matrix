import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';
import LanguageDetector from 'i18next-browser-languagedetector';

const resources = {
    en: {
        translation: {
            nav: {
                pricing: 'Pricing',
                signIn: 'Sign In',
                getStarted: 'Get Started'
            },
            sidebar: {
                dashboard: 'Dashboard',
                rooms: 'Rooms',
                skills: 'Skills',
                tasks: 'Tasks',
                review: 'Review'
            },
            home: {
                pill: 'CodePilot Matrix OS v2.0 is live',
                titlePart1: 'The operating system for',
                titlePart2: 'Agentic Intelligence',
                subtitle: 'Coordinate multiple specialized AI agents in secure Rooms. Execute complex workflows with granular permissions and quality gates.',
                startBtn: 'Start Building Free',
                pricingBtn: 'View Pricing',
                feature1: { title: 'Specialized Skills', desc: 'Give your agents discrete abilities like SEO Writing, Code Inspection, and Market Research.' },
                feature2: { title: 'Task Contracts', desc: 'Strict input/output validations guarantee your agents produce exact, structured artifacts.' },
                feature3: { title: 'Review & Quality Gate', desc: 'Keep human in the loop. Approve artifacts before the workflow proceeds to critical stages.' }
            },
            auth: {
                login: {
                    title: 'Welcome Back',
                    subtitle: 'Sign in to continue to MatrixOS',
                    emailLabel: 'Email address',
                    emailPlaceholder: 'name@company.com',
                    passwordLabel: 'Password',
                    rememberMe: 'Remember me',
                    forgotPassword: 'Forgot password?',
                    submit: 'Sign In',
                    noAccount: 'Don\'t have an account?',
                    createOne: 'Create one'
                },
                register: {
                    title: 'Create Account',
                    subtitle: 'Join MatrixOS to unlock your potential',
                    nameLabel: 'Full name',
                    namePlaceholder: 'John Doe',
                    submit: 'Get Started',
                    hasAccount: 'Already have an account?',
                    signIn: 'Sign in'
                }
            },
            pricing: {
                titlePart1: 'Simple, Transparent',
                titlePart2: 'Pricing',
                subtitle: 'Choose the perfect plan for your AI agent workspace. Upgrade or downgrade at any time.',
                mostPopular: 'Most Popular',
                starter: { name: 'Starter', desc: 'Perfect for individual developers and hobbyists.', f1: '100 Agent Executions / mo', f2: 'Basic SEO Skills', f3: 'Community Support', f4: 'Standard Processing Speed', btn: 'Start Free' },
                pro: { name: 'Pro', desc: 'For professional creators and small teams.', f1: 'Unlimited Agent Executions', f2: 'Advanced SEO & Code Skills', f3: 'Priority Email Support', f4: 'Private Workspaces', f5: 'Fast Processing Speed', btn: 'Upgrade to Pro' },
                enterprise: { name: 'Enterprise', desc: 'For large organizations requiring scale and security.', f1: 'Everything in Pro', f2: 'Custom Skill Integrations', f3: 'Dedicated Success Manager', f4: 'SAML SSO & Advanced Security', f5: 'On-Premise Deployment Option', btn: 'Contact Sales' }
            },
            dashboard: {
                title: 'Dashboard',
                subtitle: 'Manage your AI agent workspaces, tasks, and reviews.',
                quickDemo: 'Quick Demo',
                quickDemoDesc: 'Spin up a 3-node demo workflow instantly.',
                createRoom: 'Create Room',
                createRoomDesc: 'Set up a new controlled execution space.',
                workflows: 'Workflows',
                workflowsDesc: 'Design and manage node-chain pipelines.',
                loading: 'Loading…',
                demoCreated: 'Demo Created',
                viewTask: 'View Task',
                reviewTask: 'Review Task',
                taskMonitor: 'Task Monitor',
                reviewQueue: 'Review Queue'
            },
            rooms: {
                title: 'Room Management',
                subtitle: 'Create and manage execution spaces for your AI agents.',
                createRoom: 'Create Room',
                nameLabel: 'Room Name',
                namePlaceholder: 'e.g. SEO Production Room',
                workflowLabel: 'Workflow ID',
                passwordLabel: 'Room Password',
                descLabel: 'Description',
                descPlaceholder: 'Describe the purpose of this room…',
                createBtn: 'Create Room',
                created: 'Room Created Successfully',
                createTask: 'Create Task',
                submitTask: 'Submit Task'
            },
            taskMonitor: {
                title: 'Task Monitor',
                subtitle: 'Real-time view of task progress, contracts, and artifacts.',
                statusTitle: 'Status Overview',
                contractTitle: 'Current Contract',
                refresh: 'Refresh',
                state: 'State',
                step: 'Current Step',
                version: 'Version',
                nodeName: 'Node Name',
                retry: 'Retries',
                description: 'Description',
                requiredFields: 'Required Output Fields',
                artifacts: 'Submitted Artifacts',
                goReview: 'Go to Review',
                lookup: 'Look Up Task'
            },
            reviewDash: {
                title: 'Review Dashboard',
                statusTitle: 'Task Status',
                decisionTitle: 'Decision',
                feedback: 'Feedback',
                feedbackPlaceholder: 'Optional feedback for the agent…',
                approve: 'Approve',
                reject: 'Reject',
                scoreTitle: 'Score',
                commentPlaceholder: 'Optional comment…',
                submitScore: 'Submit Score',
                maxRevisions: 'Max Revisions',
                lookup: 'Look Up Task'
            }
        }
    },
    zh: {
        translation: {
            nav: {
                pricing: '定价',
                signIn: '登入',
                getStarted: '免费开始'
            },
            sidebar: {
                dashboard: '控制面板',
                rooms: '执行空间',
                skills: '技能注册',
                tasks: '任务监控',
                review: '审核中心'
            },
            home: {
                pill: 'CodePilot Matrix OS 2.0 现已发布',
                titlePart1: '专为智能体打造的',
                titlePart2: '原生操作系统',
                subtitle: '在安全的沙箱房间内协同多个专业级 AI 智能体，通过细粒度权限管控与质量门禁，执行复杂的业务工作流。',
                startBtn: '免费开始构建',
                pricingBtn: '查看定价方案',
                feature1: { title: '原子级专业技能', desc: '为你的智能体赋予细分领域的特长：SEO 写作、代码审查、竞品研究等专属器官钉。' },
                feature2: { title: '结构化产物契约', desc: '严格的输入输出校验，确保智能体稳定产出符合业务预期的格式化最终制品。' },
                feature3: { title: '人工干预质量门禁', desc: '保持人机协作最佳距离。在工作流推进到关键节点前，由人类审批通过。' }
            },
            auth: {
                login: {
                    title: '欢迎回来',
                    subtitle: '登入以继续使用 MatrixOS',
                    emailLabel: '邮箱地址',
                    emailPlaceholder: 'name@company.com',
                    passwordLabel: '密码',
                    rememberMe: '自动登录',
                    forgotPassword: '忘记密码？',
                    submit: '登入系统',
                    noAccount: '还没有账号？',
                    createOne: '立即注册'
                },
                register: {
                    title: '创建账号',
                    subtitle: '加入 MatrixOS，释放智能体的无界潜能',
                    nameLabel: '您的姓名',
                    namePlaceholder: '张三',
                    submit: '开启旅程',
                    hasAccount: '已经有账号了？',
                    signIn: '直接登入'
                }
            },
            pricing: {
                titlePart1: '简单透明的',
                titlePart2: '定价策略',
                subtitle: '为你的 AI 智能体工作空间选择最合适的方案，支持随时升级或降级。',
                mostPopular: '最受欢迎',
                starter: { name: '入门版', desc: '为独立开发者与个人爱好者量身定制。', f1: '每月 100 次节点执行', f2: '基础 SEO 生成技能', f3: '社区讨论解答支持', f4: '标准集群推理速度', btn: '免费开始使用' },
                pro: { name: '专业版', desc: '面向专业创作者与小型敏捷协作团队。', f1: '无限次数节点执行', f2: '高级 SEO 与全量代码技能', f3: '专家优先邮件支持', f4: '团队私有工作隔离区', f5: '优先队列快速响应', btn: '升级至专业版' },
                enterprise: { name: '企业版', desc: '面向对规模化、安全性有苛刻要求的大型组织。', f1: '包含专业版所有功能', f2: '企业专有器官钉定制', f3: '专属客户成功经理', f4: 'SAML SSO 及高级内网安全', f5: '支持私有化集群部署', btn: '联系销售团队' }
            },
            dashboard: {
                title: '控制面板',
                subtitle: '管理你的 AI 智能体工作空间、任务和审核。',
                quickDemo: '快速演示',
                quickDemoDesc: '一键启动 3 节点演示工作流。',
                createRoom: '创建房间',
                createRoomDesc: '搭建一个全新的受控执行空间。',
                workflows: '工作流管理',
                workflowsDesc: '设计和管理节点链处理管线。',
                loading: '加载中…',
                demoCreated: '演示已创建',
                viewTask: '查看任务',
                reviewTask: '进入审核',
                taskMonitor: '任务监控',
                reviewQueue: '审核队列'
            },
            rooms: {
                title: '房间管理',
                subtitle: '创建和管理 AI 智能体的执行空间。',
                createRoom: '创建房间',
                nameLabel: '房间名称',
                namePlaceholder: '例如 SEO 批量生产间',
                workflowLabel: '工作流 ID',
                passwordLabel: '房间密码',
                descLabel: '描述',
                descPlaceholder: '描述这个房间的用途…',
                createBtn: '创建房间',
                created: '房间创建成功',
                createTask: '创建任务',
                submitTask: '提交任务'
            },
            taskMonitor: {
                title: '任务监控',
                subtitle: '实时查看任务推进状态、契约详情与已提交制品。',
                statusTitle: '状态总览',
                contractTitle: '当前节点契约',
                refresh: '刷新',
                state: '状态',
                step: '当前步骤',
                version: '版本',
                nodeName: '节点名称',
                retry: '重试次数',
                description: '任务描述',
                requiredFields: '要求输出字段',
                artifacts: '已提交制品',
                goReview: '前往审核',
                lookup: '查询任务'
            },
            reviewDash: {
                title: '审核中心',
                statusTitle: '任务状态',
                decisionTitle: '审核决策',
                feedback: '反馈意见',
                feedbackPlaceholder: '给智能体的可选反馈…',
                approve: '通过',
                reject: '驳回',
                scoreTitle: '质量评分',
                commentPlaceholder: '可选评语…',
                submitScore: '提交评分',
                maxRevisions: '最大修订轮次',
                lookup: '查询任务'
            }
        }
    }
};

i18n
    .use(LanguageDetector)
    .use(initReactI18next)
    .init({
        resources,
        fallbackLng: 'en',
        interpolation: {
            escapeValue: false
        }
    });

export default i18n;
