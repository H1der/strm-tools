import axios from 'axios'
import { ElMessage } from 'element-plus'
import router from '../router'

const api = axios.create({
  baseURL: '',
  timeout: 120000,
})

api.interceptors.request.use((config) => {
  const token = localStorage.getItem('token')
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

api.interceptors.response.use(
  (res) => res,
  (err) => {
    const status = err.response?.status
    // 引擎目录浏览返回 401 表示引擎令牌失效（非登录态失效），应明确报错而不是踢回登录页
    const url: string = err.config?.url || ''
    const isEngineFsBrowse = /\/engines\/\d+\/fs$/.test(url)
    // 登录失败（401 = 用户名或密码错误）不是会话过期，同样走错误提示分支
    const isLoginAttempt = /\/api\/auth\/login$/.test(url)
    if (status === 401 && !isEngineFsBrowse && !isLoginAttempt) {
      localStorage.removeItem('token')
      router.push({ name: 'login' })
    } else {
      const msg = err.response?.data?.error || err.message || '请求失败'
      ElMessage.error(msg)
    }
    return Promise.reject(err)
  }
)

export default api
