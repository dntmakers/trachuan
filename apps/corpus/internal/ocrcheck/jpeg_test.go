package ocrcheck

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"danny.vn/trachuan/internal/pdftext"
)

func TestJPEGRender_Completion(t *testing.T) {
	for _, mode := range []string{"complete", "missing", "metadata count", "malformed metadata", "missing and truncated", "extra", "replacement", "extra and truncated", "extra and malformed", "extra and duplicate", "truncated", "exit"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			renderer := PopplerRenderer{tools: &popplerTools{info: "info", raster: "raster"}, command: func(_ context.Context, dir, tool string, _ []string, out io.Writer) (RenderStats, error) {
				if tool == "info" {
					if mode == "malformed metadata" {
						_, _ = fmt.Fprintln(out, "Pages: 1\nPage 1 MediaBox: malformed")
						return RenderStats{}, nil
					}
					_, _ = fmt.Fprintln(out, "Pages: 2\nPage 1 MediaBox: 0 0 72 72\nPage 1 CropBox: 0 0 72 72\nPage 2 MediaBox: 0 0 72 72\nPage 2 CropBox: 0 0 72 72")
					return RenderStats{}, nil
				}
				calls++
				var b bytes.Buffer
				img := image.NewGray(image.Rect(0, 0, 64, 64))
				for y := 0; y < 64; y++ {
					for x := 0; x < 64; x++ {
						img.SetGray(x, y, color.Gray{Y: uint8((x*x + y*37) % 256)})
					}
				}
				if err := jpeg.Encode(&b, img, nil); err != nil {
					t.Fatal(err)
				}
				for i := 1; i <= 2; i++ {
					if (mode == "missing" || mode == "missing and truncated" || mode == "replacement") && i == 2 {
						continue
					}
					data := b.Bytes()
					if mode == "truncated" && i == 2 || mode == "missing and truncated" && i == 1 {
						data = data[:len(data)*4/5]
						if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
							t.Fatalf("truncated header: %v", err)
						}
						if _, err := jpeg.Decode(bytes.NewReader(data)); err == nil {
							t.Fatal("truncated image fully decodes")
						}
					}
					if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("page-%02d.jpg", i)), data, 0600); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "extra" || mode == "replacement" || mode == "extra and truncated" || mode == "extra and malformed" || mode == "extra and duplicate" {
					data := b.Bytes()
					if mode == "extra and truncated" {
						data = data[:len(data)*4/5]
					}
					if err := os.WriteFile(filepath.Join(dir, "page-03.jpg"), data, 0600); err != nil {
						t.Fatal(err)
					}
					if mode == "extra and duplicate" {
						if err := os.WriteFile(filepath.Join(dir, "page-1.jpg"), b.Bytes(), 0600); err != nil {
							t.Fatal(err)
						}
					}
					if mode == "extra and malformed" {
						if err := os.WriteFile(filepath.Join(dir, "page-invalid.jpg"), b.Bytes(), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
				if mode == "exit" {
					return RenderStats{ExitCode: 1}, nil
				}
				return RenderStats{}, nil
			}}
			pages := 2
			if mode == "metadata count" {
				pages = 1
			}
			paths, cleanup, err := renderer.RenderJPEG(context.Background(), smallPDF(), pages)
			if cleanup != nil {
				defer cleanup()
			}
			if mode == "complete" {
				if err != nil || len(paths) != 2 || calls != 1 {
					t.Fatalf("paths=%v calls=%d err=%v", paths, calls, err)
				}
			} else if err == nil {
				t.Fatal("accepted incomplete render")
			} else if (mode == "missing" || mode == "metadata count" || mode == "extra" || mode == "replacement") != errors.Is(err, pdftext.ErrRenderedPageCount) {
				t.Fatalf("incorrect error classification: %v", err)
			}
		})
	}
}

func TestJPEGRender_Deadline(t *testing.T) {
	if jpegRenderTimeout(1) != 32*time.Second || jpegRenderTimeout(12) != 54*time.Second {
		t.Fatal("incorrect document deadline")
	}
}

func TestJPEGRender_GroupsAndScratchLimit(t *testing.T) {
	t.Run("groups", func(t *testing.T) {
		var calls [][]string
		r := PopplerRenderer{tools: &popplerTools{info: "info", raster: "raster"}, command: func(_ context.Context, dir, tool string, args []string, out io.Writer) (RenderStats, error) {
			if tool == "info" {
				_, _ = fmt.Fprintln(out, "Pages: 3\nPage 1 MediaBox: 0 0 72 72\nPage 1 CropBox: 0 0 72 72\nPage 2 MediaBox: 0 0 72 72\nPage 2 CropBox: 0 0 72 72\nPage 3 MediaBox: 0 0 14400 14400\nPage 3 CropBox: 0 0 72 72")
				return RenderStats{}, nil
			}
			calls = append(calls, append([]string(nil), args...))
			var b bytes.Buffer
			if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 2, 2)), nil); err != nil {
				t.Fatal(err)
			}
			first, _ := strconv.Atoi(args[5])
			last, _ := strconv.Atoi(args[7])
			for i := first; i <= last; i++ {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("page-%d.jpg", i)), b.Bytes(), 0600); err != nil {
					t.Fatal(err)
				}
			}
			return RenderStats{}, nil
		}}
		paths, cleanup, err := r.RenderJPEG(context.Background(), smallPDF(), 3)
		if err != nil {
			t.Fatal(err)
		}
		defer cleanup()
		want := [][]string{{"-jpeg", "-jpegopt", "quality=90", "-gray", "-f", "1", "-l", "2", "-r", "200", "-cropbox", "-scale-to", "200", "input.pdf", "page"}, {"-jpeg", "-jpegopt", "quality=90", "-gray", "-f", "3", "-l", "3", "-r", "15", "-cropbox", "-scale-to", "15", "input.pdf", "page"}}
		if !reflect.DeepEqual(calls, want) || len(paths) != 3 {
			t.Fatalf("calls=%v paths=%v", calls, paths)
		}
	})
	t.Run("scratch", func(t *testing.T) {
		script := filepath.Join(t.TempDir(), "writer")
		if err := os.WriteFile(script, []byte("#!/bin/sh\n/bin/dd if=/dev/zero of=excess bs=1 seek=256000000 count=1 2>/dev/null\nwhile :; do printf x >> growing; done\n"), 0700); err != nil {
			t.Fatal(err)
		}
		var work string
		r := PopplerRenderer{tools: &popplerTools{info: "info", raster: "raster"}, command: func(ctx context.Context, dir, tool string, _ []string, out io.Writer) (RenderStats, error) {
			work = dir
			if tool == "info" {
				_, _ = fmt.Fprintln(out, "Pages: 1\nPage 1 MediaBox: 0 0 72 72\nPage 1 CropBox: 0 0 72 72")
				return RenderStats{}, nil
			}
			return runCommand(ctx, dir, script, nil, out)
		}}
		_, cleanup, err := r.RenderJPEG(context.Background(), smallPDF(), 1)
		if cleanup != nil {
			cleanup()
		}
		if err != RenderTooLarge {
			t.Fatalf("error=%v", err)
		}
		if _, err := os.Stat(work); !os.IsNotExist(err) {
			t.Fatal("scratch was not removed")
		}
	})
}

func TestJPEGPages_ExtraPageReadError(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"page-1.jpg", "page-2.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	readErr := errors.New("synthetic read error")
	_, err := jpegPages(context.Background(), dir, 1, func(path string) error {
		if filepath.Base(path) == "page-2.jpg" {
			return readErr
		}
		return nil
	})
	if !errors.Is(err, readErr) {
		t.Fatalf("extra page read error: %v", err)
	}
}

func TestJPEGPages_BoundsDirectoryEntries(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < maxPages+3; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("other-%d", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := jpegPages(context.Background(), dir, 1, nil); err == nil || errors.Is(err, pdftext.ErrRenderedPageCount) {
		t.Fatalf("unbounded directory error: %v", err)
	}
}

func TestJPEGPages_OrderAndComponents(t *testing.T) {
	dir := t.TempDir()
	var gray, rgb bytes.Buffer
	if err := jpeg.Encode(&gray, image.NewGray(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&rgb, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 12; i++ {
		name := fmt.Sprintf("page-%d.jpg", i)
		if i%2 == 0 {
			name = fmt.Sprintf("page-%03d.jpg", i)
		}
		if err := os.WriteFile(filepath.Join(dir, name), gray.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := jpegPages(context.Background(), dir, 12, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, path := range paths {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "page-"), ".jpg"))
		if err != nil || n != i+1 {
			t.Fatalf("incorrect order %v", paths)
		}
	}
	if err := os.WriteFile(paths[0], rgb.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := jpegPages(context.Background(), dir, 12, nil); err != nil {
		t.Fatalf("rejected three-component JPEG: %v", err)
	}
}

func TestJPEGRender_InterruptedValidation(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline"} {
		for _, pages := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/%d", mode, pages), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					var ctx context.Context
					var cancel context.CancelFunc
					if mode == "deadline" {
						ctx, cancel = context.WithTimeout(context.Background(), 10*time.Millisecond) //nolint:forbidigo // deadline behavior under test
					} else {
						ctx, cancel = context.WithCancel(context.Background())
					}
					defer cancel()
					var dir string
					validations := 0
					r := PopplerRenderer{tools: &popplerTools{info: "info", raster: "raster"}}
					r.command = func(_ context.Context, work, tool string, _ []string, out io.Writer) (RenderStats, error) {
						dir = work
						if tool == "info" {
							_, _ = fmt.Fprintf(out, "Pages: %d\n", pages)
							for n := 1; n <= pages; n++ {
								_, _ = fmt.Fprintf(out, "Page %d MediaBox: 0 0 72 72\nPage %d CropBox: 0 0 72 72\n", n, n)
							}
							return RenderStats{}, nil
						}
						var b bytes.Buffer
						if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 2, 2)), nil); err != nil {
							t.Fatal(err)
						}
						for n := 1; n <= pages; n++ {
							if err := os.WriteFile(filepath.Join(work, fmt.Sprintf("page-%d.jpg", n)), b.Bytes(), 0600); err != nil {
								t.Fatal(err)
							}
						}
						return RenderStats{}, nil
					}
					r.validateJPEG = func(path string) error {
						validations++
						if mode == "cancel" {
							cancel()
						} else {
							<-ctx.Done()
							synctest.Wait()
						}
						return validateJPEG(path)
					}
					paths, cleanup, err := r.RenderJPEG(ctx, smallPDF(), pages)
					if cleanup != nil {
						defer cleanup()
					}
					if err == nil || err.Error() != "render_failed" || len(paths) != 0 {
						t.Fatalf("paths=%v err=%v", paths, err)
					}
					if validations != 1 {
						t.Fatalf("validated %d pages after interruption", validations)
					}
					if _, err := os.Stat(dir); !os.IsNotExist(err) {
						t.Fatal("scratch retained")
					}
				})
			})
		}
	}
}
