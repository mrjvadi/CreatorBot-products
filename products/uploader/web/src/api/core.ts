// The one fetch wrapper. Every lane's api/<lane>.ts imports call and ApiError
// from here. The server's own error sentence is shown as it is.
import { createApi } from '@kit/api'

export { ApiError } from '@kit/api'

export const { call } = createApi({ showServerText: true, fallback: (status) => `Error (${status})` })
