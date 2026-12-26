/**
 * 认证 API 客户端
 */

import {apiClient} from './api'
import type {LoginRequest, LoginResponse, RefreshTokenRequest, RefreshTokenResponse} from '../types/auth'


export const authApi = {
    /**
     * 管理员登录
     */
    async login(data: LoginRequest): Promise<LoginResponse> {
        const response = await apiClient.post<LoginResponse>(
            `/admin/api/auth/login`,
            data
        )
        return response.data
    },

    /**
     * 刷新访问令牌
     */
    async refreshToken(data: RefreshTokenRequest): Promise<RefreshTokenResponse> {
        const response = await apiClient.post<RefreshTokenResponse>(
            `/admin/api/auth/refresh`,
            data
        )
        return response.data
    },

    /**
     * 修改密码；其它登录会话失效，返回当前会话的新令牌
     */
    async changePassword(data: { old_password: string; new_password: string }): Promise<RefreshTokenResponse> {
        const response = await apiClient.post<RefreshTokenResponse>('/admin/api/auth/change-password', data)
        return response.data
    }
}
