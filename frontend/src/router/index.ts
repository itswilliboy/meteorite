import { createRouter, createWebHistory, type RouteRecordRaw } from "vue-router"
// import HomeView from "../views/HomeView.vue"
import { currentUser, setCurrentUser } from "@/composables/useAuth"

const dashRoutes = [
  {
    path: "home",
    name: "dashHome",
    component: () => import("@/views/dash/DashHomeView.vue")
  },
  {
    path: "images",
    name: "dashImages",
    component: () => import("@/views/dash/DashImageView.vue")
  },
  {
    path: "links",
    name: "dashLinks",
    component: () => import("@/views/dash/DashLinkView.vue")
  },
  {
    path: "settings",
    name: "dashSettings",
    component: () => import("@/views/dash/DashSettingsView.vue")
  },
  {
    path: "admin",
    name: "dashAdmin",
    component: () => import("@/views/dash/DashAdminView.vue")
  },
  {
    path: "admin/users/:id",
    name: "dashAdminUser",
    component: () => import("@/views/dash/DashAdminUserView.vue")
  }
] satisfies RouteRecordRaw[]

const router = createRouter({
  history: createWebHistory(import.meta.env.BASE_URL),
  routes: [
    {
      path: "/",
      name: "home",
      // component: HomeView
      redirect: () => (currentUser.value ? "/dash/home" : "/login")
    },
    {
      path: "/login",
      name: "login",
      component: () => import("@/views/LoginView.vue")
    },
    { path: "/:pathMatch(.*)", name: "NotFound", component: () => import("@/views/NotFoundView.vue") },
    {
      path: "/dash",
      redirect: "/dash/home",
      name: "dash",
      children: dashRoutes
    }
  ]
})

let sessionChecked = false

const checkSession = async () => {
  sessionChecked = true
  const resp = await fetch("/api/ping").catch(() => null)
  if (resp?.status === 401) setCurrentUser(null)
}

router.beforeEach(async to => {
  if (!sessionChecked && currentUser.value) await checkSession()

  if (to.name === "login" && currentUser.value) return "/dash/home"
  if (to.path.startsWith("/dash") && !currentUser.value) return "/login"
})

export default router
