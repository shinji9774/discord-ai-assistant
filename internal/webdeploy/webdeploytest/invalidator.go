package webdeploytest

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudfront"
)

// Invalidation は作られた無効化のうち、検証に使う項目。
type Invalidation struct {
	DistributionID string
	Paths          []string
}

// Invalidator は webdeploy.Invalidator のインメモリ実装。
type Invalidator struct {
	Error         error // 空でなければ CreateInvalidation が返す。
	invalidations []Invalidation
}

// Invalidations は作られた無効化を呼ばれた順に返す。
func (i *Invalidator) Invalidations() []Invalidation {
	return i.invalidations
}

func (i *Invalidator) CreateInvalidation(_ context.Context, in *cloudfront.CreateInvalidationInput, _ ...func(*cloudfront.Options)) (*cloudfront.CreateInvalidationOutput, error) {
	if i.Error != nil {
		return nil, i.Error
	}
	i.invalidations = append(i.invalidations, Invalidation{
		DistributionID: aws.ToString(in.DistributionId),
		Paths:          in.InvalidationBatch.Paths.Items,
	})
	return &cloudfront.CreateInvalidationOutput{}, nil
}
