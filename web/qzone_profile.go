package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// QzoneProfile is the public space name and description.
type QzoneProfile struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// QzoneProfileUpdate distinguishes omitted fields from explicitly empty ones.
type QzoneProfileUpdate struct {
	Name        *string
	Description *string
}

// StringOption returns a pointer for optional string API fields.
func StringOption(value string) *string { return &value }

// GetQzoneProfile reads the selected space; empty targetUIN selects selfUIN.
func (c *Client) GetQzoneProfile(ctx context.Context, selfUIN, targetUIN string) (*QzoneProfile, error) {
	if targetUIN == "" {
		targetUIN = selfUIN
	}
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return nil, err
	}
	query := url.Values{
		"uin": {targetUIN}, "vuin": {selfUIN}, "fupdate": {"1"},
		"rd": {strconv.FormatFloat(c.random(), 'g', -1, 64)}, "g_tk": {BKN(cookies)},
	}
	body, err := c.text(ctx, http.MethodGet, withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/base.qzone.qq.com/cgi-bin/user/cgi_userinfo_get_all"), query), nil, cookieHeader(cookies), requestOptions{})
	if err != nil {
		return nil, err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return nil, err
	}
	if err := requiredZeroCode("qzone profile", response); err != nil {
		return nil, err
	}
	data, ok := childObject(response, "data")
	if !ok {
		return nil, errors.New("invalid qzone profile response")
	}
	name, nameOK := data["spacename"].(string)
	description, descriptionOK := data["desc"].(string)
	if !nameOK || !descriptionOK {
		return nil, errors.New("invalid qzone profile response")
	}
	return &QzoneProfile{Name: name, Description: description}, nil
}

// SetQzoneProfile updates only supplied fields using QQ's field bitmap.
func (c *Client) SetQzoneProfile(ctx context.Context, selfUIN string, profile QzoneProfileUpdate) error {
	cookies, err := c.getCookies(ctx, "qzone.qq.com")
	if err != nil {
		return err
	}
	form := url.Values{"uin": {selfUIN}, "pageindex": {"3"}, "fupdate": {"1"}}
	bitmap := 0
	if profile.Name != nil {
		form.Set("spacename", strings.ReplaceAll(*profile.Name, "\r", ""))
		bitmap |= 2048
	}
	if profile.Description != nil {
		form.Set("desc", strings.ReplaceAll(*profile.Description, "\r", ""))
		bitmap |= 4096
	}
	form.Set("mb", strconv.Itoa(bitmap))
	api := withQuery(endpoint(c.endpoints.QzoneH5, "/proxy/domain/w.qzone.qq.com/cgi-bin/user/cgi_apply_updateuserinfo_new"), url.Values{"g_tk": {BKN(cookies)}})
	body, err := c.text(ctx, http.MethodPost, api, []byte(form.Encode()), formHeader(cookies), requestOptions{})
	if err != nil {
		return err
	}
	response, err := ParseQzoneJSON(body)
	if err != nil {
		return err
	}
	return requiredZeroCode("qzone profile update", response)
}
