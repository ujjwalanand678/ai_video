import { apiFetch } from "./api";

export interface UserProfile {
  id: string;
  email: string;
  full_name: string;
  avatar_url: string;
  tier_status: string;
  credits_left: number;
}

export interface LoginResponse {
  token: string;
}

const TOKEN_KEY = "token";

export function getStoredToken(): string | null {
  if (typeof window === "undefined") return null;
  return localStorage.getItem(TOKEN_KEY);
}

function setTokenCookie(token: string) {
  document.cookie = `token=${token}; path=/; max-age=604800; SameSite=Lax`;
}

function clearTokenCookie() {
  document.cookie = "token=; path=/; max-age=0; SameSite=Lax";
}

export function storeToken(token: string) {
  localStorage.setItem(TOKEN_KEY, token);
  setTokenCookie(token);
}

export function clearToken() {
  localStorage.removeItem(TOKEN_KEY);
  clearTokenCookie();
}

export async function login(email: string, password: string): Promise<string> {
  const data = await apiFetch<LoginResponse>("/auth/login", {
    method: "POST",
    body: JSON.stringify({ email, password }),
  });
  storeToken(data.token);
  return data.token;
}

export interface RegisterResponse {
  id: string;
  email: string;
  full_name: string;
  credit_balance: number;
  message: string;
}

// The backend register endpoint returns 201 WITHOUT a token.
// The user must log in after registering.
export async function register(
  email: string,
  password: string,
  fullName: string
): Promise<RegisterResponse> {
  return apiFetch<RegisterResponse>("/auth/register", {
    method: "POST",
    body: JSON.stringify({ email, password, full_name: fullName }),
  });
}

export async function fetchProfile(token: string): Promise<UserProfile> {
  return apiFetch<UserProfile>("/user/profile", {}, token);
}