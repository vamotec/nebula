package main

import (
	"context"
	"fmt"
	"log"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func main() {
	// 创建 MinIO 客户端
	client, err := minio.New("localhost:9000", &minio.Options{
		Creds:  credentials.NewStaticV4("minioadmin", "minioadmin", ""),
		Secure: false,
	})
	if err != nil {
		log.Fatalf("Failed to create client: %v", err)
	}

	// 测试连接
	buckets, err := client.ListBuckets(context.Background())
	if err != nil {
		log.Fatalf("Failed to list buckets: %v", err)
	}

	fmt.Println("Successfully connected to MinIO!")
	fmt.Println("Buckets:")
	for _, bucket := range buckets {
		fmt.Printf("  - %s\n", bucket.Name)
	}

	// 检查特定 bucket
	exists, err := client.BucketExists(context.Background(), "usd-files")
	if err != nil {
		log.Fatalf("Failed to check bucket: %v", err)
	}
	fmt.Printf("\nBucket 'usd-files' exists: %v\n", exists)
}
