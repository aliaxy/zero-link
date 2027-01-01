import http from './http'

export const listLinks = (params, foreground = false) =>
  http.get('/admin/links', { params, foreground })

export const getLink = (id, foreground = false) =>
  http.get(`/admin/links/${id}`, { foreground })

export const createLink = (body) =>
  http.post('/admin/links', body, { foreground: true })

export const updateLink = (id, body) =>
  http.patch(`/admin/links/${id}`, body, { foreground: true })

export const deleteLink = (id) =>
  http.delete(`/admin/links/${id}`, { foreground: true })

export const getLinkStats = (id, params, foreground = false) =>
  http.get(`/admin/links/${id}/stats`, { params, foreground })
