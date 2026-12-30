import { useCallback, useRef, useState } from 'react'

/** 同一底层错误保留身份，新的操作失败重新触发短提示，不清除失败与草稿。 */
export default function useAIWorkspaceNotice() {
  const [error, setErrorState] = useState('')
  const [errorVersion, setErrorVersion] = useState(0)
  const errorRef = useRef('')
  const setError = useCallback((message: string) => {
    if (message && message !== errorRef.current) setErrorVersion(current => current + 1)
    errorRef.current = message
    setErrorState(message)
  }, [])
  const setFreshError = useCallback((message: string) => {
    if (message) setErrorVersion(current => current + 1)
    errorRef.current = message
    setErrorState(message)
  }, [])
  return { error, errorVersion, setError, setFreshError }
}
