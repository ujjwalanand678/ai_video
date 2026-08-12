package com.example.aivideogenerator.ui.gallery

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.*
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.example.aivideogenerator.data.local.CachedVideo
import com.example.aivideogenerator.viewmodel.MainViewModel

@Composable
fun GalleryScreen(viewModel: MainViewModel, onVideoSelected: (String) -> Unit) {
    val videos by viewModel.cachedVideos.collectAsState(initial = emptyList())

    if (videos.isEmpty()) {
        Box(modifier = Modifier.fillMaxSize(), contentAlignment = androidx.compose.ui.Alignment.Center) {
            Text("No generated videos found. Start creating!")
        }
    } else {
        LazyColumn(
            modifier = Modifier.fillMaxSize().padding(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            items(videos) { video ->
                VideoRow(video = video, onPlayClick = { onVideoSelected(video.videoUrl) })
            }
        }
    }
}

@Composable
fun VideoRow(video: CachedVideo, onPlayClick: () -> Unit) {
    Card(
        modifier = Modifier
            .fillMaxWidth()
            .clickable { onPlayClick() }
    ) {
        Column(modifier = Modifier.padding(16.dp)) {
            Text(text = video.id, style = MaterialTheme.typography.titleMedium)
            Spacer(modifier = Modifier.height(4.dp))
            Text(text = "Aspect: ${video.aspectRatio} | Duration: ${video.duration}s", style = MaterialTheme.typography.bodySmall)
            Spacer(modifier = Modifier.height(8.dp))
            Button(onClick = onPlayClick) {
                Text("Play Video")
            }
        }
    }
}
