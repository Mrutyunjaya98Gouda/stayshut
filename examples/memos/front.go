// front stands before Memos, whose REST interface names the login cookie
// Grpc-Metadata-Set-Cookie. It gives the header its real name back.
package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
)

func main() {
	u, _ := url.Parse("http://memos")
	p := httputil.NewSingleHostReverseProxy(u)
	p.Transport = &http.Transport{MaxIdleConnsPerHost: 16, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", os.Args[2])
	}}
	p.ModifyResponse = func(r *http.Response) error {
		for _, c := range r.Header.Values("Grpc-Metadata-Set-Cookie") {
			r.Header.Add("Set-Cookie", c)
		}
		return nil
	}
	_ = http.ListenAndServe("127.0.0.1:"+os.Args[1], p)
}
