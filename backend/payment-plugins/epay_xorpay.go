package paymentplugins

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// XorPay 仅在指定的兼容入口使用无 .php 后缀的下单路径。
func isXorPay(base string) bool {
	return strings.EqualFold(base, "https://xorpay.com/yipay") || strings.EqualFold(base, "https://xorpay.com:443/yipay")
}

// XorPay 已停用带明文商户密钥的易支付查单接口。原生查单只提供状态，
// 成功通知通过验签及金额、流水号校验后才可以入账。
func (p *EpayProvider) queryXorPay(ctx context.Context, config Config, orderNo string) (Result, error) {
	aid := strings.TrimSpace(config["pid"])
	query := url.Values{"order_id": {orderNo}, "sign": {epayMD5Hex(orderNo + config["key"])}}
	endpoint := "https://xorpay.com/api/query2/" + url.PathEscape(aid) + "?" + query.Encode()
	response, _, err := p.getJSON(ctx, endpoint)
	if err != nil {
		return Result{}, err
	}
	if (response["order_id"] != "" && response["order_id"] != orderNo) ||
		(response["out_trade_no"] != "" && response["out_trade_no"] != orderNo) ||
		(response["aid"] != "" && response["aid"] != aid) {
		return Result{}, errors.New("XorPay 查询结果与订单不匹配")
	}
	status := response["status"]
	result := Result{MerchantOrderNo: orderNo, ProviderStatus: status, Currency: "CNY"}
	switch status {
	case "not_exist":
		return Result{}, ErrOrderNotFound
	case "expire":
		result.Closed = true
	case "new":
	case "payed", "success", "fee_error":
		// 未收到有效通知时阻止重新下单、关单或仅按状态发放积分。
		return Result{}, &ProviderError{Code: "xorpay_payment_unconfirmed", Message: "XorPay 订单待核实，请检查支付回调"}
	default:
		return Result{}, &ProviderError{Code: "xorpay_query_failed", Message: "XorPay 未返回有效订单状态"}
	}
	return result, nil
}
