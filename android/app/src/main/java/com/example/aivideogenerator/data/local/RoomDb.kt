package com.example.aivideogenerator.data.local

import androidx.room.*
import kotlinx.coroutines.flow.Flow

@Entity(tableName = "videos_cache")
data class CachedVideo(
    @PrimaryKey val id: String,
    val jobId: String,
    val userId: String,
    val videoUrl: String,
    val posterUrl: String,
    val duration: Int,
    val aspectRatio: String,
    val providerUsed: String,
    val createdAt: String
)

@Dao
interface VideoDao {
    @Query("SELECT * FROM videos_cache ORDER BY createdAt DESC")
    fun getAllVideos(): Flow<List<CachedVideo>>

    @Insert(onConflict = OnConflictStrategy.REPLACE)
    suspend fun insertVideos(videos: List<CachedVideo>)

    @Query("DELETE FROM videos_cache")
    suspend fun clearCache()
}

@Database(entities = [CachedVideo::class], version = 1, exportSchema = false)
abstract class AppDatabase : RoomDatabase() {
    abstract fun videoDao(): VideoDao
}
