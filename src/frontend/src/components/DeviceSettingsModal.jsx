import { useEffect, useState } from 'react'
import {
  Cable,
  ChevronDown,
  ChevronUp,
  Loader2,
  Network,
  Save,
  SlidersHorizontal,
  Wifi,
} from 'lucide-react'
import toast from 'react-hot-toast'
import Modal from './Modal'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'
import {
  CONNECTION_TYPES,
  FIRMWARE_TYPES,
  MACHINE_TYPES,
  addDevice,
  buildDeviceSettingsPayload,
  inferConnectionMethod,
  updateDevice,
  validateDeviceSettings,
} from '../api/cncApi'

const TYPE_ICONS = {
  COM: Cable,
  IP: Network,
  WIFI: Wifi,
}

function createInitialForm(machine) {
  if (!machine) {
    return {
      name: '',
      connectionMethod: 'COM',
      connectionData: '',
      type: '',
      firmware: '',
      dimensions: { width: '', length: '', height: '' },
      light: { hasLight: false, rgbLight: false },
      fileStorage: false,
      storageFilesFMT: '',
    }
  }

  return {
    name: machine.name || '',
    connectionMethod:
      machine.connectionMethod || inferConnectionMethod(machine.connection),
    connectionData: machine.connection || '',
    type: machine.type || '',
    firmware: machine.firmware || '',
    dimensions: {
      width: machine.dimensions?.width ? String(machine.dimensions.width) : '',
      length: machine.dimensions?.length ? String(machine.dimensions.length) : '',
      height: machine.dimensions?.height ? String(machine.dimensions.height) : '',
    },
    light: {
      hasLight: Boolean(machine.light?.hasLight),
      rgbLight: Boolean(machine.light?.rgbLight),
    },
    fileStorage: Boolean(machine.fileStorage),
    storageFilesFMT: machine.storageFilesFMT || '',
  }
}

function hasAdvancedValues(machine) {
  if (!machine) return false
  return Boolean(
    machine.type ||
      machine.firmware ||
      machine.dimensions?.width ||
      machine.dimensions?.length ||
      machine.dimensions?.height ||
      machine.light?.hasLight ||
      machine.fileStorage ||
      machine.storageFilesFMT
  )
}

export default function DeviceSettingsModal({ open, machine = null, onClose }) {
  const { syncMachines, upsertMachineLocally } = useCnc()
  const { t } = useLocalization()
  const isEditing = Boolean(machine?.uniqueKey)

  const [form, setForm] = useState(() => createInitialForm(machine))
  const [showAdvanced, setShowAdvanced] = useState(() => hasAdvancedValues(machine))
  const [errors, setErrors] = useState({})
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open) return
    setForm(createInitialForm(machine))
    setShowAdvanced(hasAdvancedValues(machine))
    setErrors({})
  }, [open, machine])

  const clearError = (field) => {
    setErrors((prev) => {
      if (!prev[field]) return prev
      const next = { ...prev }
      delete next[field]
      return next
    })
  }

  const handleMethodChange = (nextMethod) => {
    setForm((prev) => ({
      ...prev,
      connectionMethod: nextMethod,
      connectionData: isEditing ? prev.connectionData : '',
    }))
    clearError('connectionData')
  }

  const handleFieldChange = (field, value) => {
    setForm((prev) => ({ ...prev, [field]: value }))
    clearError(field)
  }

  const handleDimensionChange = (axis, value) => {
    setForm((prev) => ({
      ...prev,
      dimensions: { ...prev.dimensions, [axis]: value },
    }))
    clearError('dimensions')
  }

  const handleClose = () => {
    if (submitting) return
    setErrors({})
    onClose?.()
  }

  const handleSubmit = async (e) => {
    e.preventDefault()

    const validationErrors = validateDeviceSettings(form)
    if (Object.keys(validationErrors).length > 0) {
      setErrors(validationErrors)
      const firstErrorKey = Object.values(validationErrors)[0]
      toast.error(t(`deviceSettings.errors.${firstErrorKey}`))
      return
    }

    setErrors({})
    setSubmitting(true)
    try {
      if (isEditing) {
        await updateDevice(machine.uniqueKey, form)
        upsertMachineLocally({
          uniqueKey: machine.uniqueKey,
          ...buildDeviceSettingsPayload(form),
        })
        syncMachines()
        toast.success(t('deviceSettings.updateSuccess'))
      } else {
        const ack = await addDevice(form)
        if (ack && typeof ack === 'object') {
          const returnedKey = ack.uniqueKey || ack.UniqueKey || ack.device?.uniqueKey
          if (returnedKey) {
            upsertMachineLocally({
              uniqueKey: returnedKey,
              ...buildDeviceSettingsPayload(form),
              ...(ack.device && typeof ack.device === 'object' ? ack.device : {}),
            })
          }
        }
        syncMachines()
        toast.success(t('deviceSettings.createSuccess'))
      }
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
      title={isEditing ? t('deviceSettings.editTitle') : t('deviceSettings.createTitle')}
      subtitle={
        isEditing ? t('deviceSettings.editSubtitle') : t('deviceSettings.createSubtitle')
      }
    >
      <form onSubmit={handleSubmit} className="space-y-5">
        {/* Machine Name */}
        <div className="space-y-1.5">
          <label
            htmlFor="cnc-device-name"
            className="block text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400"
          >
            {t('deviceSettings.nameLabel')}
          </label>
          <input
            id="cnc-device-name"
            type="text"
            value={form.name}
            onChange={(e) => handleFieldChange('name', e.target.value)}
            placeholder={t('deviceSettings.namePlaceholder')}
            aria-invalid={Boolean(errors.name)}
            className={`input-field text-sm ${
              errors.name
                ? 'border-rose-500 focus:border-rose-500 focus:ring-rose-500/20 dark:border-rose-500'
                : ''
            }`}
            autoFocus
            disabled={submitting}
          />
          {errors.name && (
            <p className="text-xs text-rose-600 dark:text-rose-400">
              {t(`deviceSettings.errors.${errors.name}`)}
            </p>
          )}
        </div>

        {/* Connection Method */}
        <div className="space-y-2">
          <span className="block text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
            {t('deviceSettings.methodLabel')}
          </span>
          <div className="grid grid-cols-3 gap-2.5">
            {CONNECTION_TYPES.map((item) => {
              const Icon = TYPE_ICONS[item]
              const active = form.connectionMethod === item
              return (
                <button
                  key={item}
                  type="button"
                  disabled={submitting}
                  onClick={() => handleMethodChange(item)}
                  className={`flex flex-col items-center gap-1.5 rounded-xl border px-3 py-3 text-sm font-medium transition-all ${
                    active
                      ? 'border-primary-500 bg-primary-50 text-primary-700 ring-2 ring-primary-500/20 dark:bg-primary-950/50 dark:text-primary-300 dark:border-primary-500'
                      : 'border-slate-200 bg-white text-slate-600 hover:border-slate-300 hover:bg-slate-50 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-300 dark:hover:border-slate-700'
                  }`}
                >
                  <Icon className="h-4 w-4" />
                  <span className="text-xs">{t(`deviceSettings.types.${item}.label`)}</span>
                </button>
              )
            })}
          </div>
        </div>

        {/* Connection Address / Parameters */}
        <div className="space-y-1.5">
          <label
            htmlFor="cnc-connection-data"
            className="block text-xs font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400"
          >
            {t('deviceSettings.dataLabel')}
          </label>
          <input
            id="cnc-connection-data"
            type="text"
            value={form.connectionData}
            onChange={(e) => handleFieldChange('connectionData', e.target.value)}
            placeholder={t(`deviceSettings.types.${form.connectionMethod}.placeholder`)}
            aria-invalid={Boolean(errors.connectionData)}
            className={`input-field font-mono text-sm ${
              errors.connectionData
                ? 'border-rose-500 focus:border-rose-500 focus:ring-rose-500/20 dark:border-rose-500'
                : ''
            }`}
            disabled={submitting}
          />
          {errors.connectionData ? (
            <p className="text-xs text-rose-600 dark:text-rose-400">
              {t(`deviceSettings.errors.${errors.connectionData}`)}
            </p>
          ) : (
            <p className="text-xs text-slate-500 dark:text-slate-400">
              {t(`deviceSettings.types.${form.connectionMethod}.hint`)}
            </p>
          )}
        </div>

        {/* Advanced / Optional CNC_DTO Settings */}
        <div className="rounded-xl border border-slate-200 bg-slate-50/70 dark:border-slate-800 dark:bg-slate-800/35">
          <button
            type="button"
            onClick={() => setShowAdvanced((v) => !v)}
            className="flex w-full items-center justify-between px-3.5 py-2.5 text-xs font-medium text-slate-700 hover:text-slate-900 dark:text-slate-300 dark:hover:text-slate-100"
          >
            <span className="flex items-center gap-2">
              <SlidersHorizontal className="h-3.5 w-3.5 text-slate-400" />
              <span>{t('deviceSettings.advancedTitle')}</span>
            </span>
            {showAdvanced ? (
              <ChevronUp className="h-4 w-4 text-slate-400" />
            ) : (
              <ChevronDown className="h-4 w-4 text-slate-400" />
            )}
          </button>

          {showAdvanced && (
            <div className="space-y-4 border-t border-slate-200 px-3.5 py-3.5 dark:border-slate-800">
              {/* Type & Firmware */}
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <label
                    htmlFor="cnc-machine-type"
                    className="block text-[11px] font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400"
                  >
                    {t('deviceSettings.machineTypeLabel')}
                  </label>
                  <select
                    id="cnc-machine-type"
                    value={form.type}
                    onChange={(e) => handleFieldChange('type', e.target.value)}
                    disabled={submitting}
                    className="input-field h-9 py-1 text-xs"
                  >
                    <option value="">{t('deviceSettings.autoDetect')}</option>
                    {MACHINE_TYPES.map((typeOption) => (
                      <option key={typeOption} value={typeOption}>
                        {typeOption}
                      </option>
                    ))}
                    {form.type && !MACHINE_TYPES.includes(form.type) && (
                      <option value={form.type}>{form.type}</option>
                    )}
                  </select>
                </div>

                <div className="space-y-1">
                  <label
                    htmlFor="cnc-firmware"
                    className="block text-[11px] font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400"
                  >
                    {t('deviceSettings.firmwareLabel')}
                  </label>
                  <select
                    id="cnc-firmware"
                    value={form.firmware}
                    onChange={(e) => handleFieldChange('firmware', e.target.value)}
                    disabled={submitting}
                    className="input-field h-9 py-1 text-xs"
                  >
                    <option value="">{t('deviceSettings.autoDetect')}</option>
                    {FIRMWARE_TYPES.map((fw) => (
                      <option key={fw} value={fw}>
                        {fw}
                      </option>
                    ))}
                    {form.firmware && !FIRMWARE_TYPES.includes(form.firmware) && (
                      <option value={form.firmware}>{form.firmware}</option>
                    )}
                  </select>
                </div>
              </div>

              {/* Build Volume (Immutable) */}
              <div className="space-y-1.5">
                <span className="block text-[11px] font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400">
                  {t('deviceSettings.dimensionsLabel')}
                </span>
                <div className="grid grid-cols-3 gap-2">
                  {[
                    { key: 'width', label: t('deviceSettings.width') },
                    { key: 'length', label: t('deviceSettings.length') },
                    { key: 'height', label: t('deviceSettings.height') },
                  ].map((dim) => (
                    <div key={dim.key}>
                      <label className="mb-1 block text-[10px] text-slate-400">
                        {dim.label}
                      </label>
                      <input
                        type="number"
                        min="0"
                        step="1"
                        value={form.dimensions[dim.key]}
                        onChange={(e) => handleDimensionChange(dim.key, e.target.value)}
                        placeholder="0"
                        disabled={submitting}
                        className="input-field h-8 px-2.5 py-1 font-mono text-xs"
                      />
                    </div>
                  ))}
                </div>
                {errors.dimensions && (
                  <p className="text-xs text-rose-600 dark:text-rose-400">
                    {t(`deviceSettings.errors.${errors.dimensions}`)}
                  </p>
                )}
              </div>

              {/* Light & Storage Options */}
              <div className="space-y-2.5 pt-1">
                <div className="flex flex-wrap items-center gap-4 text-xs text-slate-700 dark:text-slate-300">
                  <label className="flex cursor-pointer items-center gap-2 select-none">
                    <input
                      type="checkbox"
                      checked={form.light.hasLight}
                      disabled={submitting}
                      onChange={(e) =>
                        setForm((prev) => ({
                          ...prev,
                          light: {
                            hasLight: e.target.checked,
                            rgbLight: e.target.checked ? prev.light.rgbLight : false,
                          },
                        }))
                      }
                      className="rounded border-slate-300 text-primary-600 focus:ring-primary-500 dark:border-slate-600 dark:bg-slate-800"
                    />
                    <span>{t('deviceSettings.hasLight')}</span>
                  </label>

                  {form.light.hasLight && (
                    <label className="flex cursor-pointer items-center gap-2 select-none">
                      <input
                        type="checkbox"
                        checked={form.light.rgbLight}
                        disabled={submitting}
                        onChange={(e) =>
                          setForm((prev) => ({
                            ...prev,
                            light: { ...prev.light, rgbLight: e.target.checked },
                          }))
                        }
                        className="rounded border-slate-300 text-primary-600 focus:ring-primary-500 dark:border-slate-600 dark:bg-slate-800"
                      />
                      <span>{t('deviceSettings.rgbLight')}</span>
                    </label>
                  )}

                  <label className="flex cursor-pointer items-center gap-2 select-none">
                    <input
                      type="checkbox"
                      checked={form.fileStorage}
                      disabled={submitting}
                      onChange={(e) => handleFieldChange('fileStorage', e.target.checked)}
                      className="rounded border-slate-300 text-primary-600 focus:ring-primary-500 dark:border-slate-600 dark:bg-slate-800"
                    />
                    <span>{t('deviceSettings.fileStorage')}</span>
                  </label>
                </div>

                {form.fileStorage && (
                  <div className="space-y-1">
                    <label
                      htmlFor="cnc-storage-fmt"
                      className="block text-[11px] font-medium uppercase tracking-wider text-slate-500 dark:text-slate-400"
                    >
                      {t('deviceSettings.storageFormatsLabel')}
                    </label>
                    <input
                      id="cnc-storage-fmt"
                      type="text"
                      value={form.storageFilesFMT}
                      onChange={(e) =>
                        handleFieldChange('storageFilesFMT', e.target.value)
                      }
                      placeholder=".gcode,.gco,.nc"
                      disabled={submitting}
                      className="input-field h-8 font-mono text-xs"
                    />
                  </div>
                )}
              </div>
            </div>
          )}
        </div>

        {/* Submit */}
        <div className="flex items-center justify-end gap-2 pt-1">
          <button
            type="button"
            onClick={handleClose}
            disabled={submitting}
            className="btn-secondary py-2 text-xs sm:text-sm"
          >
            {t('common.cancel')}
          </button>
          <button
            type="submit"
            disabled={!form.name.trim() || !form.connectionData.trim() || submitting}
            className="btn-primary py-2 text-xs sm:text-sm disabled:opacity-50 disabled:pointer-events-none"
          >
            {submitting ? (
              <>
                <Loader2 className="h-4 w-4 animate-spin" />
                <span>{t('deviceSettings.saving')}</span>
              </>
            ) : (
              <>
                <Save className="h-4 w-4" />
                <span>
                  {isEditing ? t('deviceSettings.saveEdit') : t('deviceSettings.saveNew')}
                </span>
              </>
            )}
          </button>
        </div>
      </form>
    </Modal>
  )
}
