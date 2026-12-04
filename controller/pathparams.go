package controller

import "strconv"

// PathParam looks up a native named parameter or an OperationPath key/value pair.
func (c *Context) PathParam(name string) (string, bool) {
	v := c.Request.PathValue(name)
	return v, v != ""
}

// PathParamString requires a nonempty path parameter.
func (c *Context) PathParamString(name string) (string, error) {
	if value, ok := c.PathParam(name); ok {
		return value, nil
	}
	return "", &HTTPError{Status: 400, Code: "missing_path_parameter"}
}

// PathParamInt requires a signed base-10 integer fitting the platform int.
// Return the error from the controller action to render an HTTP 400 problem.
func (c *Context) PathParamInt(name string) (int, error) {
	value, err := c.PathParamString(name)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, &HTTPError{Status: 400, Code: "invalid_path_integer", Cause: err}
	}
	return n, nil
}
