package main

import (
	"sync"

	"github.com/gin-gonic/gin"
)

type App struct {
	store            Store
	storage          PhotoStorage
	queue            PhotoQueue
	wg               sync.WaitGroup
	largeUploadSlots chan struct{}
	partUploadSlots  chan struct{}
}

func NewApp(store Store, storage PhotoStorage, queue PhotoQueue) *App {
	return &App{
		store:            store,
		storage:          storage,
		queue:            queue,
		largeUploadSlots: make(chan struct{}, maxConcurrentLargeUploads),
		partUploadSlots:  make(chan struct{}, maxGlobalMultipartPartUploads),
	}
}

func (a *App) WaitBackground() {
	a.wg.Wait()
}

func (a *App) Router() *gin.Engine {
	router := gin.New()
	router.Use(gin.Recovery())

	router.GET("/health", a.health)
	router.GET("/albums", a.listAlbums)
	router.PUT("/albums/:album_id", a.putAlbum)
	router.GET("/albums/:album_id", a.getAlbum)
	router.POST("/albums/:album_id/photos", a.uploadPhoto)
	router.GET("/albums/:album_id/photos/:photo_id", a.getPhoto)
	router.DELETE("/albums/:album_id/photos/:photo_id", a.deletePhoto)

	return router
}
