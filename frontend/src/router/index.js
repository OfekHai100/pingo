import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '../store/auth'

// Route components
const Login = () => import('../views/Login.vue')
const Dashboard = () => import('../views/Dashboard.vue')
const Panel = () => import('../views/Panel.vue')
const DeviceDetails = () => import('../views/DeviceDetails.vue')
const Admin = () => import('../views/Admin.vue')
const Reports = () => import('../views/Reports.vue')
const History = () => import('../views/History.vue')
const StatusHistory = () => import('../views/StatusHistory.vue')
const DownDevices = () => import('../views/DownDevices.vue')
const CorrelatedOutages = () => import('../views/CorrelatedOutages.vue')
const FleetDevices = () => import('../views/FleetDevices.vue')
const SharedDashboards = () => import('../views/SharedDashboards.vue')
const SummaryHub = () => import('../views/SummaryHub.vue')
const SummaryHistory = () => import('../views/SummaryHistory.vue')
const NetworkSummary = () => import('../views/NetworkSummary.vue')
const WeekendSummary = () => import('../views/WeekendSummary.vue')
const NetworkHealth = () => import('../views/NetworkHealth.vue')
const TopologyList = () => import('../views/TopologyList.vue')
const TopologyEditor = () => import('../views/TopologyEditor.vue')
const Tutorial = () => import('../views/Tutorial.vue')
const routes = [
  {
    path: '/',
    redirect: '/login'
  },
  {
    path: '/login',
    name: 'Login',
    component: Login,
    meta: { requiresAuth: false }
  },
  {
    path: '/dashboard',
    name: 'Dashboard',
    component: Dashboard,
    meta: { requiresAuth: true }
  },
  {
    path: '/panel/:id',
    name: 'Panel',
    component: Panel,
    meta: { requiresAuth: true }
  },
  {
    path: '/device/:id',
    name: 'DeviceDetails',
    component: DeviceDetails,
    meta: { requiresAuth: true }
  },
  {
    path: '/admin',
    name: 'Admin',
    component: Admin,
    meta: { requiresAuth: true, requiresAdmin: true }
  },
  {
    path: '/reports',
    name: 'Reports',
    component: Reports,
    meta: { requiresAuth: true }
  },
  {
    path: '/history',
    name: 'History',
    component: History,
    meta: { requiresAuth: true }
  },
  {
    path: '/status-history',
    name: 'StatusHistory',
    component: StatusHistory,
    meta: { requiresAuth: true }
  },
  {
    path: '/status-history/down-devices',
    name: 'DownDevices',
    component: DownDevices,
    meta: { requiresAuth: true }
  },
  {
    path: '/status-history/correlated-outages',
    name: 'CorrelatedOutages',
    component: CorrelatedOutages,
    meta: { requiresAuth: true }
  },
  {
    path: '/fleet-devices',
    name: 'FleetDevices',
    component: FleetDevices,
    meta: { requiresAuth: true }
  },
  {
    path: '/shared',
    name: 'SharedDashboards',
    component: SharedDashboards,
    meta: { requiresAuth: true }
  },
  {
    path: '/summary',
    name: 'SummaryHub',
    component: SummaryHub,
    meta: { requiresAuth: true }
  },
  {
    path: '/summary-history',
    name: 'SummaryHistory',
    component: SummaryHistory,
    meta: { requiresAuth: true }
  },
  {
    path: '/network-summary',
    name: 'NetworkSummary',
    component: NetworkSummary,
    meta: { requiresAuth: true }
  },
  {
    path: '/weekend-summary',
    name: 'WeekendSummary',
    component: WeekendSummary,
    meta: { requiresAuth: true }
  },
  {
    path: '/network-health',
    name: 'NetworkHealth',
    component: NetworkHealth,
    meta: { requiresAuth: true }
  },
  {
    path: '/topologies',
    name: 'Topologies',
    component: TopologyList,
    meta: { requiresAuth: true }
  },
  {
    path: '/topologies/:id',
    name: 'TopologyEditor',
    component: TopologyEditor,
    meta: { requiresAuth: true }
  },
  {
    path: '/tutorial',
    name: 'Tutorial',
    component: Tutorial,
    meta: { requiresAuth: true }
  }
]

const router = createRouter({
  history: createWebHistory(),
  routes
})

// Navigation guard for authentication
router.beforeEach((to, from, next) => {
  const authStore = useAuthStore()
  const requiresAuth = to.matched.some(record => record.meta.requiresAuth)
  const requiresAdmin = to.matched.some(record => record.meta.requiresAdmin)

  if (requiresAuth) {
    authStore.ensureSessionFresh()
  }

  if (requiresAuth && !authStore.isAuthenticated) {
    next('/login')
  } else if (requiresAdmin && !authStore.isAdmin) {
    next('/dashboard')
  } else {
    next()
  }
})

export default router
