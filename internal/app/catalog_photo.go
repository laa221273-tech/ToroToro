package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // Register PNG decoding for uploads.
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"

	"github.com/jackc/pgx/v5"
)

const (
	maxPhotoBytes  = 10 << 20
	maxPhotoPixels = 20_000_000
	thumbnailSize  = 480
)

func (api catalogAPI) uploadPhoto(w http.ResponseWriter, r *http.Request, session adminSession) {
	dishID := r.PathValue("id")
	if !checkPathID(w, dishID, "id") {
		return
	}
	data, picture, format, err := readPhoto(w, r)
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	ctx := r.Context()
	if err := api.db.QueryRow(ctx, "SELECT id::text FROM menu_items WHERE id = $1", dishID).Scan(&dishID); err != nil {
		handleCatalogError(w, err)
		return
	}
	mediaFolder := filepath.Join(api.mediaDir, "catalog")
	if err := os.MkdirAll(mediaFolder, 0o750); err != nil {
		handleCatalogError(w, err)
		return
	}
	folder := filepath.Join(mediaFolder, randomToken())
	if err := os.Mkdir(folder, 0o750); err != nil {
		handleCatalogError(w, err)
		return
	}
	keepFiles := false
	defer func() {
		if !keepFiles {
			_ = os.RemoveAll(folder)
		}
	}()
	filename, contentType := "original.jpg", "image/jpeg"
	if format == "png" {
		filename, contentType = "original.png", "image/png"
	}
	if err := os.WriteFile(filepath.Join(folder, filename), data, 0o640); err != nil {
		handleCatalogError(w, err)
		return
	}
	thumbnail, err := os.OpenFile(filepath.Join(folder, "thumbnail.jpg"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	writeErr := jpeg.Encode(thumbnail, makeThumbnail(picture), &jpeg.Options{Quality: 84})
	if err := errors.Join(writeErr, thumbnail.Close()); err != nil {
		handleCatalogError(w, err)
		return
	}
	relativeFolder := path.Join("catalog", filepath.Base(folder))
	originalPath, thumbnailPath := path.Join(relativeFolder, filename), path.Join(relativeFolder, "thumbnail.jpg")
	value := photo{URL: "/media/" + originalPath, ThumbnailURL: "/media/" + thumbnailPath}

	tx, err := api.db.Begin(ctx)
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, "SELECT id::text FROM menu_items WHERE id = $1 FOR UPDATE", dishID).Scan(&dishID); err != nil {
		handleCatalogError(w, err)
		return
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO menu_photos (item_id, original_path, thumbnail_path, content_type, sort_order)
		SELECT $1, $2, $3, $4, COALESCE(max(sort_order) + 1, 0) FROM menu_photos WHERE item_id = $1
		RETURNING id::text, sort_order`, dishID, originalPath, thumbnailPath, contentType).Scan(&value.ID, &value.SortOrder)
	if err == nil {
		err = recordAudit(ctx, tx, session, "photo", value.ID, "create", nil, value)
	}
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	// A connection error during COMMIT may hide a successful commit. Keep the
	// files in that case so a committed menu entry never points at missing media.
	keepFiles = true
	if err := tx.Commit(ctx); err != nil {
		handleCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, value)
}

func readPhoto(w http.ResponseWriter, r *http.Request) ([]byte, image.Image, string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoBytes+(64<<10))
	reader, err := r.MultipartReader()
	if err != nil {
		return nil, nil, "", catalogError{http.StatusUnsupportedMediaType, "Отправьте фотографию как multipart/form-data.", "photo"}
	}
	part, err := reader.NextPart()
	if err != nil {
		return nil, nil, "", photoUploadError(err)
	}
	if part.FormName() != "photo" || part.FileName() == "" {
		return nil, nil, "", photoUploadError(nil)
	}
	data, err := io.ReadAll(io.LimitReader(part, maxPhotoBytes+1))
	if err != nil {
		return nil, nil, "", photoUploadError(err)
	}
	if len(data) > maxPhotoBytes {
		return nil, nil, "", photoUploadError(&http.MaxBytesError{Limit: maxPhotoBytes})
	}
	if _, err := reader.NextPart(); !errors.Is(err, io.EOF) {
		return nil, nil, "", photoUploadError(err)
	}
	info, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") {
		return nil, nil, "", catalogError{http.StatusBadRequest, "Поддерживаются фотографии JPEG и PNG.", "photo"}
	}
	if info.Width <= 0 || info.Height <= 0 || info.Width > maxPhotoPixels/info.Height {
		return nil, nil, "", catalogError{http.StatusBadRequest, "Фото должно содержать до 20 мегапикселей.", "photo"}
	}
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, nil, "", catalogError{http.StatusBadRequest, "Не удалось открыть фотографию.", "photo"}
	}
	return data, picture, format, nil
}

func photoUploadError(err error) error {
	var overLimit *http.MaxBytesError
	if errors.As(err, &overLimit) {
		return catalogError{http.StatusRequestEntityTooLarge, "Размер фотографии должен быть до 10 МБ.", "photo"}
	}
	return catalogError{http.StatusBadRequest, "Выберите один файл фотографии.", "photo"}
}

func makeThumbnail(source image.Image) image.Image {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	longest := max(width, height)
	scaleTo := min(longest, thumbnailSize)
	dstWidth, dstHeight := max(1, width*scaleTo/longest), max(1, height*scaleTo/longest)
	dst := image.NewRGBA(image.Rect(0, 0, dstWidth, dstHeight))
	for y := range dstHeight {
		top, bottom := bounds.Min.Y+y*height/dstHeight, bounds.Min.Y+(y+1)*height/dstHeight
		for x := range dstWidth {
			left, right := bounds.Min.X+x*width/dstWidth, bounds.Min.X+(x+1)*width/dstWidth
			var red, green, blue uint64
			for sy := top; sy < bottom; sy++ {
				for sx := left; sx < right; sx++ {
					r, g, b, a := source.At(sx, sy).RGBA()
					red += uint64(r + 0xffff - a)
					green += uint64(g + 0xffff - a)
					blue += uint64(b + 0xffff - a)
				}
			}
			divisor := uint64((right-left)*(bottom-top)) * 256
			dst.SetRGBA(x, y, color.RGBA{R: uint8(red / divisor), G: uint8(green / divisor), B: uint8(blue / divisor), A: 255})
		}
	}
	return dst
}

func (api catalogAPI) deletePhoto(w http.ResponseWriter, r *http.Request, session adminSession) {
	dishID, photoID := r.PathValue("id"), r.PathValue("photoId")
	if !checkPathID(w, dishID, "id") || !checkPathID(w, photoID, "photoId") {
		return
	}
	ctx := r.Context()
	var original, thumbnail string
	err := pgx.BeginFunc(ctx, api.db, func(tx pgx.Tx) error {
		var before photo
		err := tx.QueryRow(ctx, `
			DELETE FROM menu_photos WHERE item_id = $1 AND id = $2
			RETURNING id::text, original_path, thumbnail_path, sort_order`, dishID, photoID).
			Scan(&before.ID, &original, &thumbnail, &before.SortOrder)
		if err != nil {
			return err
		}
		before.URL, before.ThumbnailURL = "/media/"+original, "/media/"+thumbnail
		return recordAudit(ctx, tx, session, "photo", before.ID, "delete", before, nil)
	})
	if err != nil {
		handleCatalogError(w, err)
		return
	}
	api.removePhotoFiles(original, thumbnail)
	w.WriteHeader(http.StatusNoContent)
}

func (api catalogAPI) removePhotoFiles(original, thumbnail string) {
	root, err := os.OpenRoot(api.mediaDir)
	if err == nil {
		defer root.Close()
		for _, name := range []string{original, thumbnail} {
			if err := root.Remove(filepath.FromSlash(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Error("remove deleted photo file", "error", err)
			}
		}
		folder := path.Dir(original)
		if path.Dir(folder) == "catalog" {
			_ = root.Remove(filepath.FromSlash(folder))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		slog.Error("open media directory to remove deleted photo files", "error", err)
	}
}
