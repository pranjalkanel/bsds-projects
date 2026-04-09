package main

import (
	"sync"

	"github.com/gin-gonic/gin"
)

type App struct {
	store           Store
	asyncStore      Store
	storage         PhotoStorage
	wg              sync.WaitGroup
	partUploadSlots chan struct{}
}

func NewApp(store Store, asyncStore Store, storage PhotoStorage) *App {
	return &App{
		store:           store,
		asyncStore:      asyncStore,
		storage:         storage,
		partUploadSlots: make(chan struct{}, maxGlobalMultipartPartUploads),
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
