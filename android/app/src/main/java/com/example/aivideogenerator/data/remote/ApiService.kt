package com.example.aivideogenerator.data.remote

import retrofit2.Response
import retrofit2.http.*

data class RegisterRequest(val email: String, val password_hash: String, val full_name: String)
data class LoginRequest(val email: String, val password_hash: String)
data class AuthResponse(val token: String)

data class UserProfileResponse(
    val id: String,
    val email: String,
    val full_name: String,
    val avatar_url: String?,
    val tier_status: String,
    val credits_left: Int
)

data class GenerateRequest(
    val prompt: String,
    val type: String,
    val duration_sec: Int,
    val aspect_ratio: String,
    val settings: Map<String, String> = emptyMap()
)

data class GenerateResponse(
    val job_id: String,
    val status: String,
    val credits_cost: Int
)

data class VideoItem(
    val id: String,
    val job_id: String,
    val user_id: String,
    val video_url: String,
    val poster_url: String,
    val duration: Int,
    val aspect_ratio: String,
    val provider_used: String,
    val created_at: String
)

data class VideoListResponse(
    val data: List<VideoItem>
)

interface ApiService {
    @POST("auth/register")
    suspend fun register(@Body request: RegisterRequest): Response<AuthResponse>

    @POST("auth/login")
    suspend fun login(@Body request: LoginRequest): Response<AuthResponse>

    @GET("user/profile")
    suspend fun getProfile(@Header("Authorization") token: String): Response<UserProfileResponse>

    @POST("video/generate")
    suspend fun generateVideo(
        @Header("Authorization") token: String,
        @Body request: GenerateRequest
    ): Response<GenerateResponse>

    @GET("videos")
    suspend fun getVideos(
        @Header("Authorization") token: String,
        @Query("page") page: Int,
        @Query("limit") limit: Int
    ): Response<VideoListResponse>
}
