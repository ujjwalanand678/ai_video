package com.example.aivideogenerator.ui.studio

import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.example.aivideogenerator.viewmodel.MainViewModel

@Composable
fun StudioScreen(viewModel: MainViewModel) {
    var prompt by remember { mutableStateOf("") }
    var aspectRatio by remember { mutableStateOf("16:9") }
    var duration by remember { mutableStateOf(5) }

    val estimatedCost = 10 + ((duration - 5) / 5) * 2

    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(16.dp)
    ) {
        Text("AI Generation Studio", style = MaterialTheme.typography.titleLarge)
        Spacer(modifier = Modifier.height(8.dp))
        Text(
            "Credits: ${viewModel.profile?.credits_left ?: 0}",
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.secondary
        )

        Spacer(modifier = Modifier.height(16.dp))

        OutlinedTextField(
            value = prompt,
            onValueChange = { prompt = it },
            label = { Text("Describe your video...") },
            modifier = Modifier
                .fillMaxWidth()
                .height(120.dp)
        )

        Spacer(modifier = Modifier.height(16.dp))

        Text("Aspect Ratio", style = MaterialTheme.typography.labelLarge)
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            listOf("16:9", "9:16", "1:1").forEach { ratio ->
                Button(
                    onClick = { aspectRatio = ratio },
                    colors = if (aspectRatio == ratio) ButtonDefaults.buttonColors() else ButtonDefaults.filledTonalButtonColors(),
                    modifier = Modifier.weight(1f).padding(4.dp)
                ) {
                    Text(ratio)
                }
            }
        }

        Spacer(modifier = Modifier.height(16.dp))

        Text("Duration: ${duration}s", style = MaterialTheme.typography.labelLarge)
        Slider(
            value = duration.toFloat(),
            onValueChange = { duration = it.toInt() },
            valueRange = 5f..15f,
            steps = 1
        )

        Spacer(modifier = Modifier.height(24.dp))

        Card(
            modifier = Modifier.fillMaxWidth()
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(16.dp),
                horizontalArrangement = Arrangement.SpaceBetween
            ) {
                Column {
                    Text("Cost:", style = MaterialTheme.typography.labelSmall)
                    Text("$estimatedCost Credits", style = MaterialTheme.typography.bodyLarge)
                }
                Button(
                    onClick = { viewModel.generateVideo(prompt, aspectRatio, duration) },
                    enabled = !viewModel.isGenerating && (viewModel.profile?.credits_left ?: 0) >= estimatedCost
                ) {
                    Text("Generate")
                }
            }
        }

        if (viewModel.isGenerating || viewModel.currentJobStatus.isNotEmpty()) {
            Spacer(modifier = Modifier.height(24.dp))
            Text("Status: ${viewModel.currentJobStatus}")
            LinearProgressIndicator(
                progress = viewModel.currentProgress / 100f,
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp)
            )
        }
    }
}
