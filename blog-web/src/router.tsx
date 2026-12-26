import { lazy } from 'react'
import { createBrowserRouter } from 'react-router-dom'
import App from './App'
import RequireSession from './components/RequireSession'
import StatePanel from './components/StatePanel'
import HomeView from './views/HomeView'

const NovelView = lazy(() => import('./views/NovelView'))
const NewsView = lazy(() => import('./views/NewsView'))
// 首页随入口加载，避免主脚本执行后再串行下载首页模块；其他页面保持按需加载。
const DashboardView = lazy(() => import('./views/DashboardView'))
const TrafficMonitorView = lazy(() => import('./views/TrafficMonitorView'))
const ArticleView = lazy(() => import('./views/ArticleView'))
const AuthView = lazy(() => import('./views/AuthView'))
const ArticlesView = lazy(() => import('./views/ArticlesView'))
const EditorView = lazy(() => import('./views/EditorView'))
const ModerationView = lazy(() => import('./views/ModerationView'))
const CategoriesView = lazy(() => import('./views/CategoriesView'))
const AccountsView = lazy(() => import('./views/AccountsView'))
const ProfileView = lazy(() => import('./views/ProfileView'))
const AIView = lazy(() => import('./views/AIView'))
const NotFoundView = lazy(() => import('./views/NotFoundView'))

export const router = createBrowserRouter([{
  element: <App />,
  errorElement: <StatePanel kind="error" title="页面暂时无法打开" message="请重新加载页面后再试。" onRetry={() => window.location.reload()} />,
  children: [
    { path: '/', element: <HomeView />, handle: { title: '文章' } },
    { path: '/dashboard', element: <DashboardView />, handle: { title: '数据看板' } },
    { path: '/dashboard/traffic', element: <TrafficMonitorView />, handle: { title: '服务可用性' } },
    { path: '/novels', element: <NovelView />, handle: { title: '小说' } },
    { path: '/news', element: <NewsView />, handle: { title: '技术资讯' } },
    { path: '/articles/:id', element: <ArticleView />, handle: { title: '阅读' } },
    { path: '/login', element: <AuthView key="user-login" identity="user" />, handle: { title: '登录' } },
    { path: '/register', element: <AuthView key="register" identity="user" register />, handle: { title: '注册' } },
    { path: '/admin/login', element: <AuthView key="admin-login" identity="admin" />, handle: { title: '管理登录' } },
    { path: '/me/articles', element: <RequireSession identity="user"><ArticlesView identity="user" /></RequireSession>, handle: { title: '我的文章' } },
    { path: '/me/profile', element: <RequireSession identity="user"><ProfileView identity="user" /></RequireSession>, handle: { title: '个人资料' } },
    { path: '/write/new', element: <RequireSession identity="user" preserveEditor><EditorView identity="user" /></RequireSession>, handle: { title: '写文章' } },
    { path: '/write/:id', element: <RequireSession identity="user" preserveEditor><EditorView identity="user" /></RequireSession>, handle: { title: '编辑文章' } },
    { path: '/admin/articles', element: <RequireSession identity="admin" permission="article.read"><ArticlesView identity="admin" /></RequireSession>, handle: { title: '文章管理' } },
    { path: '/admin/profile', element: <RequireSession identity="admin"><ProfileView identity="admin" /></RequireSession>, handle: { title: '个人资料' } },
    { path: '/admin/ai', element: <RequireSession identity="admin"><AIView /></RequireSession>, handle: { title: 'AI 助手' } },
    { path: '/admin/articles/new', element: <RequireSession identity="admin" permission="article.write" preserveEditor><EditorView identity="admin" /></RequireSession>, handle: { title: '写文章' } },
    { path: '/admin/articles/:id/edit', element: <RequireSession identity="admin" permission="article.write" preserveEditor><EditorView identity="admin" /></RequireSession>, handle: { title: '编辑文章' } },
    { path: '/admin/comments', element: <RequireSession identity="admin" permission="comment.review"><ModerationView /></RequireSession>, handle: { title: '评论审核' } },
    { path: '/admin/categories', element: <RequireSession identity="admin" permission="category.manage"><CategoriesView /></RequireSession>, handle: { title: '分类管理' } },
    { path: '/admin/users', element: <RequireSession identity="admin" permission="users.read"><AccountsView kind="users" /></RequireSession>, handle: { title: '用户管理' } },
    { path: '/admin/admins', element: <RequireSession identity="admin" permission="admins.read"><AccountsView kind="admins" /></RequireSession>, handle: { title: '管理员管理' } },
    { path: '*', element: <NotFoundView />, handle: { title: '页面不存在' } },
  ],
}])
