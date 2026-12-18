package core

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"

	"nep-server/internal/utils"
)

const MaxPictureBytes = 2 << 20
const maxPictureDimension = 2048

func ReadPicture(w http.ResponseWriter, r *http.Request, field, label string) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxPictureBytes+(64<<10))
	if err := r.ParseMultipartForm(MaxPictureBytes + (64 << 10)); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return nil, &Problem{Status: 413, Code: utils.InvalidInput, Message: label + " must be at most 2 MiB"}
		}
		return nil, &Problem{Status: 400, Code: utils.InvalidInput, Message: "Send a multipart " + field + " file"}
	}
	defer r.MultipartForm.RemoveAll()
	files := r.MultipartForm.File[field]
	if len(files) != 1 {
		return nil, &Problem{Status: 400, Code: utils.InvalidInput, Message: "Provide exactly one " + field + " file"}
	}
	file, err := files[0].Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, MaxPictureBytes+1))
}

func EncodePicture(raw []byte, label string) ([]byte, string, error) {
	unsupported := &Problem{Status: 400, Code: utils.InvalidInput, Message: label + " must be a valid JPEG or PNG image"}
	if len(raw) > MaxPictureBytes {
		return nil, "", &Problem{Status: 413, Code: utils.InvalidInput, Message: label + " must be at most 2 MiB"}
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") {
		return nil, "", unsupported
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxPictureDimension || cfg.Height > maxPictureDimension {
		return nil, "", &Problem{Status: 400, Code: utils.InvalidInput, Message: label + " dimensions must be at most 2048 × 2048"}
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", unsupported
	}
	var out bytes.Buffer
	if format == "jpeg" {
		err = jpeg.Encode(&out, img, nil)
	} else {
		err = png.Encode(&out, img)
	}
	if err != nil {
		return nil, "", err
	}
	if out.Len() > MaxPictureBytes {
		return nil, "", &Problem{Status: 413, Code: utils.InvalidInput, Message: label + " must be at most 2 MiB after processing"}
	}
	return out.Bytes(), format, nil
}
