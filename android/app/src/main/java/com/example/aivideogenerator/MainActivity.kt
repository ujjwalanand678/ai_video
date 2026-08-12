package com.example.aivideogenerator

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import com.example.aivideogenerator.ui.auth.AuthScreen
import com.example.aivideogenerator.ui.gallery.GalleryScreen
import com.example.aivideogenerator.ui.player.VideoPlayerScreen
import com.example.aivideogenerator.ui.studio.StudioScreen
import com.example.aivideogenerator.viewmodel.MainViewModel
import dagger.hilt.android.AndroidEntryPoint

@AndroidEntryPoint
class MainActivity : ComponentActivity() {

    private val viewModel: MainViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            MaterialTheme {
                Surface(
                    modifier = Modifier.fillMaxSize(),
                    color = MaterialTheme.colorScheme.background
                ) {
                    var currentScreen by remember { mutableStateOf("auth") }
                    var selectedVideoUrl by remember { mutableStateOf<String?>(null) }

                    if (viewModel.token == null) {
                        AuthScreen(viewModel = viewModel) {
                            currentScreen = "studio"
                        }
                    } else {
                        Column {
                            // Top tab bar
                            TabRow(selectedTabIndex = when(currentScreen) {
                                "studio" -> 0
                                "gallery" -> 1
                                "player" -> 2
                                else -> 0
                            }) {
                                Tab(selected = currentScreen == "studio", onClick = { currentScreen = "studio" }) {
                                    Text("Studio", modifier = Modifier.padding(16.dp))
                                }
                                Tab(selected = currentScreen == "gallery", onClick = { currentScreen = "gallery" }) {
                                    Text("Gallery", modifier = Modifier.padding(16.dp))
                                }
                                if (selectedVideoUrl != null) {
                                    Tab(selected = currentScreen == "player", onClick = { currentScreen = "player" }) {
                                        Text("Player", modifier = Modifier.padding(16.dp))
                                    }
                                }
                            }

                            when (currentScreen) {
                                "studio" -> StudioScreen(viewModel = viewModel)
                                "gallery" -> GalleryScreen(viewModel = viewModel) { url ->
                                    selectedVideoUrl = url
                                    currentScreen = "player"
                                }
                                "player" -> selectedVideoUrl?.let { VideoPlayerScreen(it) }
                            }
                        }
                    }
                }
            }
        }
    }
}
