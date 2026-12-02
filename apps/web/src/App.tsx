import movingBear from '../../../assets/liu-kanshan/animations/idle.gif'
import restingBear from '../../../assets/liu-kanshan/animations/idle-still.png'
import { ServiceStatus } from './ServiceStatus'

export function App() {
  const today = new Intl.DateTimeFormat('zh-CN', {
    month: 'long', day: 'numeric', weekday: 'long',
  }).format(new Date())

  return (
    <main className="workspace">
      <header className="masthead">
        <span>学习空间</span>
        <span>{today}</span>
      </header>
      <section className="welcome" aria-labelledby="welcome-title">
        <div className="portrait">
          <picture>
            <source media="(prefers-reduced-motion: reduce)" srcSet={restingBear} />
            <img src={movingBear} alt="正在安静等你的刘看山" width="320" height="320" />
          </picture>
        </div>
        <div className="welcome-text">
          <h1 id="welcome-title">看山同学</h1>
          <p>每天进步一点点，<br />剩下的交给时间。</p>
        </div>
      </section>
      <ServiceStatus />
    </main>
  )
}
