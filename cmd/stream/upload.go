package stream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	neturl "net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/CubePathInc/cubecli/internal/api"
	"github.com/CubePathInc/cubecli/internal/cmdutil"
	"github.com/CubePathInc/cubecli/internal/output"
	"github.com/schollz/progressbar/v3"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const (
	maxVideoBytes  = 10 * gib // the API refuses a larger original (413)
	urlBatch       = 50       // presigned part URLs asked per request (the API allows 100)
	partAttempts   = 4
	maxParallel    = 16
	partPutTimeout = 10 * time.Minute
)

// retryBackoff is the pause before retry n (1-based) of a part; tests shorten it.
var retryBackoff = func(n int) time.Duration { return time.Duration(1<<(n-1)) * time.Second }

// partClient talks to the storage with the presigned URLs. It carries no credentials of ours.
var partClient = &http.Client{}

type uploadInfo struct {
	UploadID  string `json:"upload_id"`
	PartSize  int64  `json:"part_size"`
	PartCount int    `json:"part_count"`
}

type donePart struct {
	N    int    `json:"n"`
	ETag string `json:"etag"`
}

func uploadCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upload <library> <file>",
		Short: "Upload a video file and start its encoding",
		Long: `Upload a video file to a library. The file goes straight to storage in parts,
several at a time, and a part that fails is retried (with a fresh URL) before the
upload gives up. When every part is in, the encoding starts; --wait follows it
until the video is ready or failed.

The file must be between 1 byte and 10 GiB, the library must be active, and the
storage quota of the plan must have room for it. Ctrl-C cancels the upload and
discards the parts already sent. Storage is billed at Object Storage prices.`,
		Example: `  cubecli stream video upload 7f3a... talk.mp4
  cubecli stream video upload 7f3a... talk.mp4 --title "Opening talk" --parallel 8 --wait`,
		Args: cobra.ExactArgs(2),
		RunE: runUpload,
	}
	cmd.Flags().String("title", "", "Title (default: the file name without its extension)")
	cmd.Flags().Int("parallel", 4, "Parts uploaded at the same time (1-16)")
	addWaitFlags(cmd)
	return cmd
}

func runUpload(cmd *cobra.Command, args []string) error {
	lib, path := args[0], args[1]
	parallel, _ := cmd.Flags().GetInt("parallel")
	if parallel < 1 || parallel > maxParallel {
		return fmt.Errorf("--parallel must be between 1 and %d", maxParallel)
	}
	st, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", path, err)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	size := st.Size()
	if size < 1 {
		return fmt.Errorf("%s is empty", path)
	}
	if size > maxVideoBytes {
		return fmt.Errorf("%s is %s: the limit is %s per video", path, formatBytes(size), formatBytes(maxVideoBytes))
	}
	title, _ := cmd.Flags().GetString("title")
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("cannot read %s: %w", path, err)
	}
	defer f.Close()

	client := cmdutil.GetClient(cmd)
	body := map[string]interface{}{"title": title, "size": size}
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); strings.HasPrefix(ct, "video/") {
		body["content_type"] = ct
	}
	resp, err := call(cmd, "Opening upload...", func() (json.RawMessage, error) {
		return client.Post(libPath(lib)+"/videos", body)
	})
	if err != nil {
		return err
	}
	var created struct {
		video
		Upload uploadInfo `json:"upload"`
	}
	if err := parse(resp, &created); err != nil {
		return err
	}
	vid, up := created.UUID, created.Upload
	if up.PartSize <= 0 || up.PartCount <= 0 {
		return fmt.Errorf("the API returned an invalid upload plan")
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var bar *progressbar.ProgressBar
	if !cmdutil.IsJSON(cmd) && term.IsTerminal(int(os.Stderr.Fd())) {
		bar = progressbar.NewOptions64(size,
			progressbar.OptionSetWriter(os.Stderr),
			progressbar.OptionSetDescription("Uploading "+filepath.Base(path)),
			progressbar.OptionShowBytes(true),
			progressbar.OptionSetWidth(30),
			progressbar.OptionThrottle(100*time.Millisecond),
			progressbar.OptionClearOnFinish(),
		)
	} else if !cmdutil.IsJSON(cmd) {
		output.PrintInfo(fmt.Sprintf("Uploading %s (%s, %d parts of %s)", filepath.Base(path), formatBytes(size), up.PartCount, formatBytes(up.PartSize)))
	}

	parts, err := uploadParts(ctx, client, lib, vid, f, size, up, parallel, bar)
	if bar != nil {
		_ = bar.Finish()
	}
	if err != nil {
		reason := err
		if ctx.Err() != nil {
			reason = errors.New("upload cancelled")
		}
		if _, aerr := client.Post(videoPath(lib, vid)+"/upload/abort", nil); aerr != nil {
			return fmt.Errorf("%w; the upload could not be cancelled (%v): run cubecli stream video abort %s %s", reason, aerr, lib, vid)
		}
		return fmt.Errorf("%w (the upload was discarded; nothing was kept)", reason)
	}
	stop()

	resp, err = call(cmd, "Finishing upload...", func() (json.RawMessage, error) {
		return client.Post(videoPath(lib, vid)+"/upload/complete", map[string]interface{}{"parts": parts})
	})
	if err != nil {
		return fmt.Errorf("%w; the parts are uploaded: repeat with cubecli stream video abort %s %s and upload again if it keeps failing", err, lib, vid)
	}
	if shouldWait(cmd) {
		return waitAndReport(cmd, lib, vid)
	}
	if cmdutil.IsJSON(cmd) {
		return output.PrintJSON(resp)
	}
	var v video
	if err := parse(resp, &v); err != nil {
		return err
	}
	renderVideo("Video Uploaded", v)
	output.PrintInfo("It is being encoded. Follow it with: cubecli stream video wait " + lib + " " + vid)
	return nil
}

type partURL struct {
	N   int    `json:"part_number"`
	URL string `json:"url"`
}

func presign(client *api.Client, lib, vid string, nums []int) ([]partURL, error) {
	resp, err := client.Post(videoPath(lib, vid)+"/upload/parts", map[string]interface{}{"part_numbers": nums})
	if err != nil {
		return nil, err
	}
	var r struct {
		Parts []partURL `json:"parts"`
	}
	if err := parse(resp, &r); err != nil {
		return nil, err
	}
	return r.Parts, nil
}

type partJob struct {
	n   int
	url string
}

// uploadParts sends every part with `parallel` workers and returns the ETags in part order.
func uploadParts(ctx context.Context, client *api.Client, lib, vid string, f io.ReaderAt, size int64, up uploadInfo, parallel int, bar *progressbar.ProgressBar) ([]donePart, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan partJob)
	var (
		mu       sync.Mutex
		firstErr error
		etags    = make([]string, up.PartCount+1)
		sent     atomic.Int64
	)
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
		cancel()
	}

	var wg sync.WaitGroup
	for i := 0; i < parallel; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				length := up.PartSize
				if rest := size - int64(job.n-1)*up.PartSize; rest < length {
					length = rest
				}
				buf := make([]byte, length)
				if _, err := f.ReadAt(buf, int64(job.n-1)*up.PartSize); err != nil && !(errors.Is(err, io.EOF) && int64(len(buf)) == length) {
					fail(fmt.Errorf("reading part %d: %w", job.n, err))
					return
				}
				etag, err := putPart(ctx, client, lib, vid, job, buf)
				if err != nil {
					fail(err)
					return
				}
				mu.Lock()
				etags[job.n] = etag
				mu.Unlock()
				sent.Add(length)
				if bar != nil {
					_ = bar.Add64(length)
				}
			}
		}()
	}

dispatch:
	for start := 1; start <= up.PartCount; start += urlBatch {
		end := start + urlBatch - 1
		if end > up.PartCount {
			end = up.PartCount
		}
		nums := make([]int, 0, end-start+1)
		for n := start; n <= end; n++ {
			nums = append(nums, n)
		}
		urls, err := presign(client, lib, vid, nums)
		if err != nil {
			fail(err)
			break
		}
		if len(urls) != len(nums) {
			fail(fmt.Errorf("the API returned %d part URLs, expected %d", len(urls), len(nums)))
			break
		}
		for _, u := range urls {
			select {
			case jobs <- partJob{u.N, u.URL}:
			case <-ctx.Done():
				break dispatch
			}
		}
	}
	close(jobs)
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make([]donePart, 0, up.PartCount)
	for n := 1; n <= up.PartCount; n++ {
		if etags[n] == "" {
			return nil, fmt.Errorf("part %d was not uploaded", n)
		}
		out = append(out, donePart{N: n, ETag: etags[n]})
	}
	return out, nil
}

// putPart PUTs one part, asking for a fresh URL on every retry (the first one may have expired).
func putPart(ctx context.Context, client *api.Client, lib, vid string, job partJob, data []byte) (string, error) {
	url := job.url
	var lastErr error
	for attempt := 1; attempt <= partAttempts; attempt++ {
		if attempt > 1 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(retryBackoff(attempt - 1)):
			}
			urls, err := presign(client, lib, vid, []int{job.n})
			if err != nil || len(urls) != 1 {
				lastErr = fmt.Errorf("could not renew the URL of part %d: %v", job.n, err)
				continue
			}
			url = urls[0].URL
		}
		etag, err := putOnce(ctx, url, data)
		if err == nil {
			return etag, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		lastErr = err
	}
	return "", fmt.Errorf("part %d failed after %d attempts: %w", job.n, partAttempts, lastErr)
}

func putOnce(ctx context.Context, url string, data []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, partPutTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(len(data))
	resp, err := partClient.Do(req)
	if err != nil {
		// the error of net/http carries the whole presigned URL: keep only what went wrong
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return "", fmt.Errorf("storage unreachable: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*kib))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("storage answered %d", resp.StatusCode)
	}
	etag := resp.Header.Get("ETag")
	if etag == "" {
		return "", fmt.Errorf("storage sent no ETag")
	}
	return etag, nil
}
