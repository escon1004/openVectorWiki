package test

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"opennamu/route"
	"opennamu/route/tool"
)

func Test_file_upload_interrupted(t *testing.T) {
	db := File_db_storage_setup(t)

	upload_error := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, api_err := File_upload_from_reader(r.URL.Path[1:], r.Body)
		if api_err == nil {
			upload_error <- ""
			return
		}
		upload_error <- api_err.Code
	}))
	defer server.Close()

	for index, size := range []int{1000, 1 << 20} {
		name := fmt.Sprintf("cut%d", index)
		reader, writer := io.Pipe()
		request, _ := http.NewRequest(http.MethodPut, server.URL+"/"+name, reader)
		request.ContentLength = int64(size) + 500
		go func() {
			writer.Write(bytes.Repeat([]byte("a"), size))
			time.Sleep(100 * time.Millisecond)
			writer.CloseWithError(io.ErrClosedPipe)
		}()
		http.DefaultClient.Do(request)
		if code := <-upload_error; code != "file write fail" {
			t.Fatalf("interrupted upload = %q", code)
		}
		if tool.File_blob_exists(db, "file:"+name+".png") {
			t.Fatal("an interrupted upload was stored")
		}
		if _, api_err := File_upload_from_reader(name, strings.NewReader("whole")); api_err != nil {
			t.Fatalf("second upload = %+v", api_err)
		}
	}
}

func Test_file_upload_slow_does_not_block(t *testing.T) {
	File_db_storage_setup(t)

	reader, writer := io.Pipe()
	slow := make(chan bool, 1)
	go func() {
		_, api_err := File_upload_from_reader("slow", reader)
		slow <- api_err == nil
	}()
	writer.Write([]byte("first"))

	fast := make(chan bool, 1)
	go func() {
		_, api_err := File_upload_from_reader("fast", strings.NewReader("image"))
		fast <- api_err == nil
	}()
	select {
	case success := <-fast:
		if !success {
			t.Error("the other upload failed")
		}
	case <-time.After(5 * time.Second):
		t.Error("a slow upload blocks another upload")
	}
	writer.Close()
	if !<-slow {
		t.Fatal("the slow upload failed")
	}
}

func File_upload_from_reader(name string, reader io.Reader) (route.Api_file_upload_result, *tool.Api_error) {
	return route.Api_file_upload_post_reader(tool.Config{IP: "owner_ip"}, name, reader, "png", "direct_input", "", "", false, false, false)
}
