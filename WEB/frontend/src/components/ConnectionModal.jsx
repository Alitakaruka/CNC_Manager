import { useState } from 'react'
import { Cable, Loader2, Network, Plug, Wifi } from 'lucide-react'
import toast from 'react-hot-toast'
import Modal from './Modal'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'
import {
  CONNECTION_TYPES,
  connectMachine,
  validateConnectionInput,
} from '../api/cncApi'

const TYPE_ICONS = {
  COM: Cable,
  IP: Network,
  WIFI: Wifi,
}

export default function ConnectionModal({ open, onClose }) {
  const { syncMachines } = useCnc()
  const { t } = useLocalization()
  const [type, setType] = useState('COM')
  const [address, setAddress] = useState('')
  const [validationError, setValidationError] = useState(null)
  const [submitting, setSubmitting] = useState(false)

  const handleTypeChange = (nextType) => {
    setType(nextType)
    setAddress('')
    setValidationError(null)
  }

  const handleAddressChange = (e) => {
    setAddress(e.target.value)
    if (validationError) {
      setValidationError(null)
    }
  }

  const handleClose = () => {
    setValidationError(null)
    onClose?.()
  }

  const handleSubmit = async (e) => {
    e.preventDefault()

    const errorKey = validateConnectionInput(type, address)
    if (errorKey) {
      setValidationError(errorKey)
      toast.error(t(`connection.errors.${errorKey}`))
      return
    }

    setValidationError(null)
    setSubmitting(true)
    try {
      await connectMachine({
        typeOfConnection: type,
        connectionData: address.trim(),
      })
      syncMachines()
      toast.success(t('connection.success'))
      setAddress('')
      onClose?.()
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Modal
      open={open}
      onClose={handleClose}
      title={t('connection.title')}
      subtitle={t('connection.subtitle')}
    >
      <form onSubmit={handleSubmit} className="space-y-5">
        <div className="space-y-2">
          <span className="block text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
            {t('connection.typeLabel')}
          </span>
          <div className="grid grid-cols-3 gap-2.5">
            {CONNECTION_TYPES.map((item) => {
              const Icon = TYPE_ICONS[item]
              const active = type === item
              return (
                <button
                  key={item}
                  type="button"
                  onClick={() => handleTypeChange(item)}
                  className={`flex flex-col items-center gap-2 rounded-xl border px-3 py-3.5 text-sm font-medium transition-all ${
                    active
                      ? 'border-primary-500 bg-primary-50 text-primary-700 ring-2 ring-primary-500/20 dark:bg-primary-950/50 dark:text-primary-300 dark:border-primary-500'
                      : 'border-slate-200 bg-white text-slate-600 hover:border-slate-300 hover:bg-slate-50 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-300 dark:hover:border-slate-700'
                  }`}
                >
                  <Icon className="h-5 w-5" />
                  <span className="text-xs">{t(`connection.types.${item}.label`)}</span>
                </button>
              )
            })}
          </div>
        </div>

        <div className="space-y-2">
          <label
            htmlFor="cnc-connection-data"
            className="block text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400"
          >
            {t('connection.dataLabel')}
          </label>
          <input
            id="cnc-connection-data"
            type="text"
            value={address}
            onChange={handleAddressChange}
            placeholder={t(`connection.types.${type}.placeholder`)}
            aria-invalid={Boolean(validationError)}
            className={`input-field font-mono text-sm ${
              validationError
                ? 'border-rose-500 focus:border-rose-500 focus:ring-rose-500/20 dark:border-rose-500'
                : ''
            }`}
            autoFocus
            disabled={submitting}
          />
          {validationError ? (
            <p className="text-xs text-rose-600 dark:text-rose-400">
              {t(`connection.errors.${validationError}`)}
            </p>
          ) : (
            <p className="text-xs text-slate-500 dark:text-slate-400">
              {t(`connection.types.${type}.hint`)}
            </p>
          )}
        </div>

        <button
          type="submit"
          disabled={!address.trim() || submitting}
          className="btn-primary w-full justify-center py-2.5 text-sm disabled:opacity-50 disabled:pointer-events-none"
        >
          {submitting ? (
            <>
              <Loader2 className="h-4 w-4 animate-spin" />
              <span>{t('connection.connecting')}</span>
            </>
          ) : (
            <>
              <Plug className="h-4 w-4" />
              <span>{t('connection.connect')}</span>
            </>
          )}
        </button>
      </form>
    </Modal>
  )
}
