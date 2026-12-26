/**
 * 认证相关类型定义
 */

export interface LoginRequest {
    username: string
    password: string
    remember_me?: boolean
}

export interface LoginResponse {
    access_token: string
    refresh_token: string
    user: AdminUser
}

export interface RefreshTokenRequest {
    refresh_token: string
}

export interface RefreshTokenResponse {
    access_token: string
    refresh_token: string
}

export interface AdminUser {
    id: number
    username: string
    created_at: string
    last_login_at: string | null
    /** 仍在使用初始密码 */
    default_password?: boolean
}
