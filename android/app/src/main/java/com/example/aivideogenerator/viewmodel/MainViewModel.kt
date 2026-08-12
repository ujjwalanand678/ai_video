package com.example.aivideogenerator.viewmodel

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.example.aivideogenerator.data.local.CachedVideo
import com.example.aivideogenerator.data.local.VideoDao
import com.example.aivideogenerator.data.remote.*
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import okhttp3.*
import org.json.JSONObject
import javax.inject.Inject

@HiltViewModel
class MainViewModel @Inject constructor(
    private val apiService: ApiService,
    private val videoDao: VideoDao
) : ViewModel() {

    var token by mutableStateOf<String?>(null)
    var profile by mutableStateOf<UserProfileResponse?>(null)
    var isGenerating by mutableStateOf(false)
    var currentProgress by mutableStateOf(0)
    var currentJobStatus by mutableStateOf("")
    var currentVideoUrl by mutableStateOf<String?>(null)
    var errorMessage by mutableStateOf<String?>(null)

    val cachedVideos = videoDao.getAllVideos()
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5000), emptyList())

    private var webSocket: WebSocket? = null

    fun login(email: String, passwordHash: String, onSuccess: () -> Unit) {
        viewModelScope.launch {
            try {
                val res = apiService.login(LoginRequest(email, passwordHash))
                if (res.isSuccessful && res.body() != null) {
                    token = res.body()!!.token
                    fetchProfile()
                    fetchRemoteVideos()
                    connectWebSocket()
                    onSuccess()
                } else {
                    errorMessage = "Login failed: ${res.message()}"
                }
            } catch (e: Exception) {
                errorMessage = e.localizedMessage ?: "Network error"
            }
        }
    }

    fun register(email: String, passwordHash: String, fullName: String, onSuccess: () -> Unit) {
        viewModelScope.launch {
            try {
                val res = apiService.register(RegisterRequest(email, passwordHash, fullName))
                if (res.isSuccessful && res.body() != null) {
                    token = res.body()!!.token
                    fetchProfile()
                    fetchRemoteVideos()
                    connectWebSocket()
                    onSuccess()
                } else {
                    errorMessage = "Registration failed: ${res.message()}"
                }
            } catch (e: Exception) {
                errorMessage = e.localizedMessage ?: "Network error"
            }
        }
    }

    fun fetchProfile() {
        val currentToken = token ?: return
        viewModelScope.launch {
            try {
                val res = apiService.getProfile("Bearer $currentToken")
                if (res.isSuccessful) {
                    profile = res.body()
                }
            } catch (e: Exception) {
                e.printStackTrace()
            }
        }
    }

    fun generateVideo(prompt: String, ratio: String, duration: Int) {
        val currentToken = token ?: return
        isGenerating = true
        currentProgress = 0
        currentJobStatus = "QUEUED"
        currentVideoUrl = null
        errorMessage = null

        viewModelScope.launch {
            try {
                val res = apiService.generateVideo(
                    "Bearer $currentToken",
                    GenerateRequest(prompt, "text_to_video", duration, ratio)
                )
                if (res.isSuccessful && res.body() != null) {
                    currentJobStatus = res.body()!!.status
                } else {
                    errorMessage = "Generation failed to submit: ${res.message()}"
                    isGenerating = false
                }
            } catch (e: Exception) {
                errorMessage = e.localizedMessage
                isGenerating = false
            }
        }
    }

    fun fetchRemoteVideos() {
        val currentToken = token ?: return
        viewModelScope.launch {
            try {
                val res = apiService.getVideos("Bearer $currentToken", 1, 20)
                if (res.isSuccessful && res.body() != null) {
                    val items = res.body()!!.data
                    val cachedList = items.map {
                        CachedVideo(
                            id = it.id,
                            jobId = it.job_id,
                            userId = it.user_id,
                            videoUrl = it.video_url,
                            posterUrl = it.poster_url,
                            duration = it.duration,
                            aspectRatio = it.aspect_ratio,
                            providerUsed = it.provider_used,
                            createdAt = it.created_at
                        )
                    }
                    videoDao.insertVideos(cachedList)
                }
            } catch (e: Exception) {
                e.printStackTrace()
            }
        }
    }

    private fun connectWebSocket() {
        val client = OkHttpClient()
        val request = Request.Builder().url("ws://10.0.2.2:8080/api/v1/jobs/ws").build()
        webSocket = client.newWebSocket(request, object : WebSocketListener() {
            override fun onMessage(webSocket: WebSocket, text: String) {
                try {
                    val obj = JSONObject(text)
                    val progress = obj.optInt("progress", 0)
                    val status = obj.optString("type", "")
                    val resultUrl = obj.optString("result_url", "")
                    val err = obj.optString("error_message", "")

                    if (status.isNotEmpty()) {
                        currentProgress = progress
                        currentJobStatus = when (status) {
                            "job.completed" -> {
                                currentVideoUrl = resultUrl
                                isGenerating = false
                                fetchProfile()
                                fetchRemoteVideos()
                                "COMPLETED"
                            }
                            "job.failed" -> {
                                errorMessage = err
                                isGenerating = false
                                "FAILED"
                            }
                            else -> "PROCESSING"
                        }
                    }
                } catch (e: Exception) {
                    e.printStackTrace()
                }
            }
        })
    }

    fun logout() {
        token = null
        profile = null
        webSocket?.close(1000, "User logged out")
        webSocket = null
        viewModelScope.launch {
            videoDao.clearCache()
        }
    }

    override fun onCleared() {
        super.onCleared()
        webSocket?.close(1000, "ViewModel destroyed")
    }
}
