package artistv1

import (
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Dial подключается к сервису исполнителей во внутренней сети.
func Dial(target string, options ...grpc.DialOption) (*grpc.ClientConn, error) {
	direct := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithNoProxy(),
		grpc.WithDisableServiceConfig(),
	}
	return grpc.NewClient(target, append(direct, options...)...)
}
